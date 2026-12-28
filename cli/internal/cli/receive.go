package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/archive"
	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	autoFolderFormat  = "secrex-20060102-150405"
	maxAutoFolders    = 1000
	tempFolderPattern = "secrex-*"
	checkPattern      = ".secrex-check-*"
	autoTextName      = "secrex-text.txt"
	autoTitleName     = "secrex-title.txt"
	autoSessionName   = "secrex-session.json"
)

const (
	// deletedFromServer is shown only after the server has confirmed it.
	deletedFromServer = "Deleted from server."
	// ciphertextNotDeleted ends the message about a secret that no private key opened. It is true only if the secret was not
	// claimed, because claiming starts the reading session, at whose end the server deletes the secret.
	ciphertextNotDeleted = "Ciphertext was NOT deleted."

	maxSenderChars = 300
)

// printSender shows who sent a decrypted secret, if the server says so.
func (a *App) printSender(from string) {
	if from = cleanText(from); from != "" {
		fmt.Fprintf(a.stderr(), "From: %s\n", shorten(from, maxSenderChars))
	}
}

// receiveTargets holds the destinations given to receive. Text, title, and files without one are
// saved automatically.
type receiveTargets struct {
	out            string
	stdout         bool
	titleOut       string
	attachmentsDir string
	createDir      bool // attachmentsDir did not exist
	sessionOut     string
	sessionFile    string
	end            bool
	// once means that the secret cannot be received again, because its private key is gone afterwards.
	once bool
}

// check finds local problems by really creating files in every destination and removing them again.
func (t receiveTargets) check() error {
	if err := filesafe.ProbeOutputFiles(t.out, t.titleOut, t.sessionOut); err != nil {
		return &Error{Code: ExitFile, Message: "cannot write output file " + err.Error(), Err: err}
	}
	if t.attachmentsDir != "" {
		var err error
		if t.createDir {
			err = os.Mkdir(t.attachmentsDir, 0o700)
		}
		if err == nil {
			err = filesafe.ProbeDir(t.attachmentsDir)
			if t.createDir {
				_ = os.Remove(t.attachmentsDir)
			}
		}
		if err != nil {
			return &Error{Code: ExitFile, Message: "cannot write to --attachments-dir: " + err.Error(), Err: err}
		}
	}
	if (t.out != "" || t.stdout) && t.titleOut != "" && t.attachmentsDir != "" {
		return nil
	}
	// Whether anything needs the automatic folder is known only after claiming. The name of this one shows
	// that it holds nothing, in case the process is stopped before it is removed.
	dir, err := os.MkdirTemp(".", checkPattern)
	if err == nil {
		err = filesafe.ProbeDir(dir)
		_ = os.Remove(dir)
	}
	if err != nil {
		return &Error{
			Code:    ExitFile,
			Message: fmt.Sprintf("cannot save files in the current folder: %v; change to a folder you can write to, or give a destination for everything with --out or --stdout, --title-out, and --attachments-dir", err),
			Err:     err,
		}
	}
	return nil
}

// createAutoFolder creates a new 0700 folder in the current folder, named after the local time. A number is
// added if the name is taken.
func createAutoFolder() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	name := filepath.Join(cwd, time.Now().Format(autoFolderFormat))
	dir := name
	for n := 2; ; n++ {
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, os.ErrExist) || n > maxAutoFolders {
			return "", err
		}
		dir = fmt.Sprintf("%s-%d", name, n)
	}
}

// savedItem is one part of a secret. path is empty for text written to stdout.
type savedItem struct {
	label    string
	path     string
	err      error
	reported bool
}

// receiveSaver saves the parts of a claimed secret one by one. A failure never stops the others.
type receiveSaver struct {
	stderr    io.Writer
	terminal  bool // stderr is a terminal
	hidePaths func(string) string
	autoDir   string
	announced bool
	items     []savedItem
}

// record notes the result for one part. Paths the user did not choose are shown immediately.
func (s *receiveSaver) record(item savedItem, show bool) {
	if item.err == nil && show {
		s.report(item)
		item.reported = true
	}
	s.items = append(s.items, item)
}

// shown makes a path or message safe for a terminal. Elsewhere it stays exact, so that scripts can use it.
func (s *receiveSaver) shown(text string) string {
	text = s.hidePaths(text)
	if !s.terminal {
		return text
	}
	safe, _ := visibleText(text)
	return string(safe)
}

func (s *receiveSaver) report(item savedItem) {
	if item.path == "" {
		fmt.Fprintf(s.stderr, "%s: written to stdout\n", item.label)
		return
	}
	fmt.Fprintf(s.stderr, "%s: saved to %s\n", item.label, s.shown(item.path))
}

// autoFolder returns the automatic folder, creating it on first use.
func (s *receiveSaver) autoFolder() (string, error) {
	if s.autoDir == "" {
		dir, err := createAutoFolder()
		if err != nil {
			return "", fmt.Errorf("cannot create a folder in the current folder: %w", err)
		}
		s.autoDir = dir
	}
	return s.autoDir, nil
}

// saveTo writes data to the exact path the user gave.
func (s *receiveSaver) saveTo(label, path string, data []byte) {
	s.record(savedItem{label: label, path: path, err: filesafe.WritePrivateFile(path, data)}, false)
}

// saveIn writes data to dir, or to the automatic folder if dir is empty, renaming it if necessary.
func (s *receiveSaver) saveIn(dir, label, name string, data []byte) {
	var path string
	var err error
	if dir == "" {
		dir, err = s.autoFolder()
	}
	if err == nil {
		path, err = filesafe.WriteUnique(dir, name, data)
	}
	if err == nil && filepath.Base(path) != name {
		label += " (renamed)"
	}
	s.record(savedItem{label: label, path: path, err: err}, true)
}

func (s *receiveSaver) failed() bool {
	for _, item := range s.items {
		if item.err != nil {
			return true
		}
	}
	return false
}

// finishAutoFolder removes an automatic folder that stayed empty and otherwise tells the user about it once.
func (s *receiveSaver) finishAutoFolder() {
	if s.autoDir == "" || s.announced {
		return
	}
	if os.Remove(s.autoDir) == nil {
		s.autoDir = ""
		return
	}
	s.announced = true
	fmt.Fprintf(s.stderr, "Secrex created the folder %s for you. Delete it when you no longer need it.\n", s.shown(s.autoDir))
}

// saveReceived writes every part of a decrypted secret to its destination and returns the number of
// saved files. If any part fails, it still saves the rest, lists what was and was not saved, and
// returns an error, so that the caller does not destroy the secret.
func (a *App) saveReceived(ctx context.Context, res client.ReceiveResult, t receiveTargets) (int, error) {
	s := &receiveSaver{stderr: a.stderr(), terminal: isTerminalWriter(a.stderr()), hidePaths: a.hidePaths}

	// The attachment comes first, because its name must not be changed, while text and title can be renamed.
	savedFiles := 0
	attachmentLost := false
	if res.Bundle.Archive != nil || res.Bundle.AttachmentErr != nil {
		err := s.saveAttachment(ctx, res.Bundle, t)
		attachmentLost = errors.Is(err, archive.ErrInvalid) || errors.Is(err, crypto.ErrAttachment)
		if err == nil {
			savedFiles++
		} else if !attachmentLost && !t.once {
			// Files that the user named would be in the way when the same command is run again.
			t.out, t.titleOut, t.sessionOut = "", "", ""
		}
	}

	text := []byte(res.Bundle.Text)
	defer crypto.Wipe(text)
	if t.out != "" {
		s.saveTo("Text", t.out, text)
	} else if !t.stdout && len(text) > 0 {
		s.saveIn("", "Text", autoTextName, text)
	}

	title := []byte(res.Bundle.Title)
	defer crypto.Wipe(title)
	if t.titleOut != "" {
		s.saveTo("Title", t.titleOut, title)
	} else if len(title) > 0 {
		s.saveIn("", "Title", autoTitleName, title)
	}

	for _, f := range res.Bundle.Files {
		if t.createDir {
			_ = os.Mkdir(t.attachmentsDir, 0o700) // saveIn reports a folder that is missing
		}
		// The name comes from the sender, so it is quoted to keep control characters off the terminal.
		s.saveIn(t.attachmentsDir, fmt.Sprintf("File %q", f.RawName), f.RawName, f.Bytes)
		if s.items[len(s.items)-1].err == nil {
			savedFiles++
		}
	}

	if t.sessionOut != "" {
		data, err := encodeSession(res)
		if err != nil {
			s.record(savedItem{label: "Session file", err: err}, false)
		} else {
			s.saveTo("Session file", t.sessionOut, data)
			crypto.Wipe(data)
		}
	}

	// Shown before the text, which may not end with a newline.
	s.finishAutoFolder()
	changed := false
	if t.stdout {
		output := text
		if isTerminalWriter(a.stdout()) {
			output, changed = visibleText(res.Bundle.Text)
			defer crypto.Wipe(output)
		}
		// With SIGPIPE caught, a closed stdout is reported as a write error instead of ending the process.
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
		_, err := a.stdout().Write(output)
		s.record(savedItem{label: "Text", err: err}, false)
		if err == nil && len(text) > 0 && text[len(text)-1] != '\n' && a.interactiveOutput() {
			// Keep the messages that follow from looking like a part of the text.
			fmt.Fprintln(s.stderr)
		}
	}

	if !s.failed() {
		if changed {
			s.explainChanged(res, !t.end && (t.sessionFile != "" || t.sessionOut != ""))
		}
		return savedFiles, nil
	}

	for _, item := range s.items {
		if item.err == nil && !item.reported {
			s.report(item)
		}
	}
	for _, item := range s.items {
		if item.err != nil {
			fmt.Fprintf(s.stderr, "%s: NOT SAVED: %v\n", item.label, s.shown(item.err.Error()))
		}
	}
	msg := "part of the secret could not be saved, as listed above. "
	if t.once {
		if changed {
			s.explainChanged(res, false)
		}
		s.finishAutoFolder()
		return savedFiles, &Error{Code: ExitFile, Message: msg + keyIsGone + askForMore, Err: errors.New("incomplete save")}
	}
	if attachmentLost {
		msg += "The attachment itself is the problem, so receiving it again will most likely not help; ask the sender to send it again. "
	}
	sessionPath := s.keepSession(res, t)
	if changed {
		s.explainChanged(res, sessionPath != "")
	}
	if sessionPath != "" {
		msg += fmt.Sprintf("It was not destroyed on the server. Until %s you can receive it again: use the same ID or link and key, add --session-file with the path %s, and choose output paths that do not exist yet",
			formatExpiryISO(res.ExpiresAt), s.shown(sessionPath))
	} else {
		msg += "The reading session could not be saved either, so the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again"
	}
	s.finishAutoFolder()
	return savedFiles, &Error{Code: ExitFile, Message: msg, Err: errors.New("incomplete save")}
}

// saveAttachment unpacks the attachment of a v3 bundle.
func (s *receiveSaver) saveAttachment(ctx context.Context, bundle *crypto.DecryptedBundle, t receiveTargets) error {
	item := savedItem{label: "Attachment", err: bundle.AttachmentErr}
	if item.err == nil {
		item.path, item.err = s.unpack(ctx, bundle.Archive, t, &item.label)
	}
	s.record(item, true)
	return item.err
}

func (s *receiveSaver) unpack(ctx context.Context, data []byte, t receiveTargets, label *string) (string, error) {
	// Everything is checked before anything is written.
	content, err := archive.Open(data)
	if err != nil {
		return "", err
	}
	kind := "File"
	if content.Folder {
		kind = "Folder"
	}
	*label = fmt.Sprintf("%s %q", kind, content.Name)

	// An interrupt must not leave a part of the attachment behind or lose the session.
	if signals := transport.TerminationSignals(); len(signals) > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, signals...)
		defer stop()
	}
	dir := t.attachmentsDir
	created := false
	if dir == "" {
		dir, err = s.autoFolder()
	} else if t.createDir {
		if err = os.Mkdir(dir, 0o700); err == nil {
			created = true
		} else if errors.Is(err, os.ErrExist) {
			err = nil // checked again by Extract
		}
	}
	if err != nil {
		return "", err
	}
	path, err := content.Extract(ctx, dir, t.sessionFile != "")
	if err != nil && created {
		_ = os.Remove(dir) // only if it is empty
	}
	if err == nil && content.Folder {
		*label += fmt.Sprintf(" (files: %d)", content.Files)
	}
	return path, err
}

// keepUnreadSession handles a secret that the server opened, but whose content did not arrive or could not
// be decrypted. It saves the reading session, so that the secret can be received again.
func (a *App) keepUnreadSession(res client.ReceiveResult, t receiveTargets, cause error) error {
	s := &receiveSaver{stderr: a.stderr(), terminal: isTerminalWriter(a.stderr()), hidePaths: a.hidePaths}
	msg := cause.Error() + ". Nothing was saved. "
	until := "For at most 5 minutes"
	if res.ExpiresAt > 0 {
		until = "Until " + formatExpiryISO(res.ExpiresAt)
	}
	if path := s.keepSession(res, t); path != "" {
		msg += fmt.Sprintf("The secret was not destroyed on the server. %s you can receive it again: run the same command and add --session-file with the path %s",
			until, s.shown(path))
	} else {
		msg += "The reading session could not be saved either, so the secret cannot be received again. Ask the sender to send it again"
	}
	s.finishAutoFolder()
	return &Error{Code: ClassifyError(cause), Message: msg, Err: cause}
}

// explainChanged tells the user that the text on the screen is not the original. The secret can be read
// again only with its reading session, so without one the original is gone.
func (s *receiveSaver) explainChanged(res client.ReceiveResult, sessionKept bool) {
	fmt.Fprint(s.stderr, "Note: the text above is not exactly the original. It contains control characters, which are shown as codes such as \\x1b. ")
	if sessionKept {
		fmt.Fprintf(s.stderr, "To get the original, open the secret again before %s with --session-file <file> for the saved reading session and --out <file> for the text.\n",
			formatExpiryISO(res.ExpiresAt))
		return
	}
	fmt.Fprint(s.stderr, "The original was not saved, and running this command again will not bring it back. If you need it, ask the sender to send it again, and then open it with --out <file>.\n")
}

func encodeSession(res client.ReceiveResult) ([]byte, error) {
	data, err := json.MarshalIndent(protocol.SessionRecord{
		Origin:    res.Origin,
		ID:        res.ID,
		Session:   res.Session,
		ExpiresAt: res.ExpiresAt,

		RecipientEnvelope: crypto.EncodeBase64URL(res.RecipientEnvelope),
	}, "", "  ")
	if err != nil {
		return nil, errors.New("failed to encode session file")
	}
	return append(data, '\n'), nil
}

// keepSession returns the path of a file holding the reading session, saving one if the user has
// none. The server gives the secret again only to this session, and only until it expires.
func (s *receiveSaver) keepSession(res client.ReceiveResult, t receiveTargets) string {
	if t.sessionFile != "" && t.sessionFile != "-" {
		return t.sessionFile
	}
	for _, item := range s.items {
		if t.sessionOut != "" && item.path == t.sessionOut && item.err == nil {
			return t.sessionOut
		}
	}
	data, err := encodeSession(res)
	if err != nil {
		return ""
	}
	defer crypto.Wipe(data)
	if dir, err := s.autoFolder(); err == nil {
		if path, err := filesafe.WriteUnique(dir, autoSessionName, data); err == nil {
			return path
		}
	}
	// The current folder may be the problem, for example a full disk.
	dir, err := os.MkdirTemp("", tempFolderPattern)
	if err != nil {
		return ""
	}
	path, err := filesafe.WriteUnique(dir, autoSessionName, data)
	if err != nil {
		_ = os.Remove(dir)
		return ""
	}
	return path
}

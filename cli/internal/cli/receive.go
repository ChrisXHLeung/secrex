package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	autoFolderPattern = "secrex-*"
	autoTextName      = "secrex-text.txt"
	autoTitleName     = "secrex-title.txt"
	autoSessionName   = "secrex-session.json"
)

// receiveTargets holds the destinations given to receive. Text, title, and files without one are
// saved automatically.
type receiveTargets struct {
	out            string
	stdout         bool
	titleOut       string
	attachmentsDir string
	sessionOut     string
	sessionFile    string
	end            bool
}

// check finds local problems by really creating files in every destination and removing them again.
func (t receiveTargets) check() error {
	if err := filesafe.ProbeOutputFiles(t.out, t.titleOut, t.sessionOut); err != nil {
		return &Error{Code: ExitFile, Message: "cannot write output file " + err.Error(), Err: err}
	}
	if t.attachmentsDir != "" {
		if err := filesafe.ProbeDir(t.attachmentsDir); err != nil {
			return &Error{Code: ExitFile, Message: "cannot write to --attachments-dir: " + err.Error(), Err: err}
		}
	}
	if (t.out != "" || t.stdout) && t.titleOut != "" && t.attachmentsDir != "" {
		return nil
	}
	// Whether anything needs the automatic folder is known only after claiming.
	dir, err := createAutoFolder()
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

// createAutoFolder creates a new 0700 folder with a random name in the current folder.
func createAutoFolder() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return os.MkdirTemp(cwd, autoFolderPattern)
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
func (a *App) saveReceived(res client.ReceiveResult, t receiveTargets) (int, error) {
	s := &receiveSaver{stderr: a.stderr(), terminal: isTerminalWriter(a.stderr())}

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

	savedFiles := 0
	for _, f := range res.Bundle.Files {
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
	sessionPath := s.keepSession(res, t)
	if changed {
		s.explainChanged(res, sessionPath != "")
	}
	if sessionPath != "" {
		msg += fmt.Sprintf("It was not destroyed on the server. Until %s you can receive it again: use the same link or attachment and password, add --session-file with the path %s, and choose output paths that do not exist yet",
			formatExpiryISO(res.ExpiresAt), s.shown(sessionPath))
	} else {
		msg += "The reading session could not be saved either, so the secret cannot be received again. Keep what was saved, and ask the sender to send the rest again"
	}
	s.finishAutoFolder()
	return savedFiles, &Error{Code: ExitFile, Message: msg, Err: errors.New("incomplete save")}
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
	dir, err := os.MkdirTemp("", autoFolderPattern)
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

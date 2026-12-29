package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const (
	replaceFlag         = "--replace"
	nothingWithExisting = "; no key was created or submitted"

	// maxBackupNames is how many backups can have the same second in their names.
	maxBackupNames = 100
)

// existingKey is the private key that is already in the default place when 'keygen --publish' starts.
type existingKey struct {
	path      string
	data      []byte // the whole file
	publicKey string // computed from the private key, not taken from a comment
	replace   bool   // whether a new key pair takes its place
}

// findExistingKey reads the private key at path without following a symbolic link. It returns nil if nothing is there.
func findExistingKey(path string) (*existingKey, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, &Error{Code: ExitFile, Message: path + " is not a regular file and was not changed" + notSubmitted}
	}
	unusable := func(reason string, err error) (*existingKey, error) {
		return nil, &Error{Code: ExitFile, Message: path + " cannot be used and was not changed: " + reason + notSubmitted, Err: err}
	}
	data, err := readKeyFile(path)
	switch {
	case errors.Is(err, filesafe.ErrInputTooLarge):
		return unusable("it is too large for a private key", err)
	case errors.Is(err, filesafe.ErrPathEscape):
		return unusable("its folder is a symbolic link, or the file was replaced while it was read", err)
	case err != nil:
		return unusable("it cannot be read", err)
	}
	publicKey, err := publicKeyOf(data)
	if err != nil {
		crypto.Wipe(data)
		return unusable(err.Error(), err)
	}
	return &existingKey{path: path, data: data, publicKey: publicKey}, nil
}

func readKeyFile(path string) ([]byte, error) {
	return filesafe.ReadPrivateFile(filepath.Dir(path), filepath.Base(path), maxIdentityFileBytes)
}

// publicKeyOf computes the public key of the only private key in the content of a file.
func publicKeyOf(data []byte) (string, error) {
	keys, err := recipient.ParsePrivateKeys(data)
	if err != nil {
		return "", err
	}
	defer keys.Wipe()
	return keys.PostQuantumPublicKey()
}

// unchanged reports whether the file still has the content that was read first.
func (k *existingKey) unchanged() bool {
	data, err := readKeyFile(k.path)
	defer crypto.Wipe(data)
	return err == nil && bytes.Equal(data, k.data)
}

func (k *existingKey) changedError() error {
	return &Error{Code: ExitFile, Message: k.path + " was changed by another program in the meantime" + nothingWithExisting}
}

// chooseExistingKey asks whether to use the key or to replace it. Without a terminal, the key is used.
func (a *App) chooseExistingKey(k *existingKey) error {
	in := a.interactiveInput()
	if in == nil || !isTerminalWriter(a.stderr()) {
		return nil
	}
	w := a.stderr()
	fmt.Fprintf(w, "A private key already exists: %s\n"+
		"  1) Use it and submit its public key. The file is not changed\n"+
		"  2) Create a new key pair and replace it, for example after a leak\n"+
		"  3) Cancel\n", k.path)
	for {
		raw, err := ttyinput.ReadLine(in, w, "Choose [1]: ")
		switch {
		case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrInputEnded):
			return &Error{Code: ExitUsage, Message: err.Error() + nothingWithExisting, Err: err}
		case err != nil && !errors.Is(err, ttyinput.ErrLineTooLong):
			return &Error{Code: ExitFile, Message: "failed to read the answer" + nothingWithExisting, Err: err}
		}
		if err == nil {
			switch strings.ToLower(strings.TrimSpace(string(raw))) {
			case "", "1":
				return nil
			case "2":
				k.replace = true
				return nil
			case "3", "b":
				return &Error{Code: ExitUsage, Message: "canceled" + nothingWithExisting}
			}
		}
		fmt.Fprintln(w, "Type one of the choices above.")
	}
}

// replaceWithNew puts a new key pair in the place of k, after saving the old file under another name. After an error, no
// public key was shown, and the old private key is still at its path or in the backup that the error names.
func (k *existingKey) replaceWithNew(now time.Time) (publicKey, backup string, err error) {
	file, publicKey, err := recipient.GeneratePrivateKey(now)
	if err != nil {
		return "", "", &Error{Code: ExitCrypto, Message: err.Error() + nothingWithExisting, Err: err}
	}
	defer crypto.Wipe(file)
	if backup, err = k.backUp(now); err != nil {
		return "", "", &Error{
			Code:    ExitFile,
			Message: fmt.Sprintf("cannot back up %s: %v; it was not changed%s", k.path, err, nothingWithExisting),
			Err:     err,
		}
	}
	// Another program may have replaced the file since it was read. Its key is not in the backup.
	if !k.unchanged() {
		return "", "", &Error{Code: ExitFile, Message: k.changedError().Error() + "; the private key that was there before is saved in " + backup}
	}
	if err := filesafe.ReplacePrivateFile(filepath.Dir(k.path), filepath.Base(k.path), file); err != nil {
		message := fmt.Sprintf("cannot save the new private key in %s: %v; ", k.path, err)
		if k.unchanged() && os.Remove(backup) == nil {
			message += "the old one was not changed"
		} else {
			message += "the old one is also saved in " + backup
		}
		return "", "", &Error{Code: ExitFile, Message: message + notSubmitted, Err: err}
	}
	saved, err := readKeyFile(k.path)
	defer crypto.Wipe(saved)
	if err == nil && bytes.Equal(saved, file) {
		var savedPublicKey string
		if savedPublicKey, err = publicKeyOf(saved); err == nil && savedPublicKey == publicKey {
			return publicKey, backup, nil
		}
	}
	return "", "", &Error{
		Code:    ExitFile,
		Message: fmt.Sprintf("the new private key in %s could not be read back correctly; the old one is saved in %s%s", k.path, backup, notSubmitted),
		Err:     err,
	}
}

// backUp saves the old file next to it under a name that does not exist yet.
func (k *existingKey) backUp(now time.Time) (string, error) {
	name := k.path + ".old-" + now.UTC().Format("20060102T150405Z")
	for i := 1; ; i++ {
		path := name
		if i > 1 {
			path = fmt.Sprintf("%s-%d", name, i)
		}
		saved, err := filesafe.CreatePrivateFile(path, k.data)
		if err == nil {
			return saved, nil
		}
		if !errors.Is(err, filesafe.ErrFileExists) || i == maxBackupNames {
			return "", err
		}
	}
}

// printReplaced says what the old private key is still needed for.
func (a *App) printReplaced(d *delivery, backup string) {
	fmt.Fprintf(a.stderr(), "\nAbout the old key pair:\n"+
		"  - Secrets that were sent to the old public key open with:\n"+
		"    secrex receive <ID> --identity %s\n"+
		"  - Until %s confirms the new public key on the website, secrets from there are\n"+
		"    still encrypted for the old one, if it was confirmed before.\n"+
		"  - If the old public key is also in your own account, replace it at\n"+
		"    %s/public-keys\n"+
		"  - 7 days after the new public key is confirmed everywhere, every secret for the\n"+
		"    old one has expired, and the backup can be deleted. After a leak, it can be\n"+
		"    deleted at once; unread secrets for the old key can then not be opened.\n",
		shellPath(backup), d.to, d.origin)
}

// shellPath quotes a path for a shell if it has other characters than those of an ordinary path.
func shellPath(path string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+:@", r)
	}
	if strings.IndexFunc(path, func(r rune) bool { return !plain(r) }) < 0 {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

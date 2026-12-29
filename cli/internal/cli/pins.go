package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/pinstore"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const expectFlag = "--expect-fingerprint"

func parseFingerprints(values []string) ([]string, error) {
	fingerprints := make([]string, 0, len(values))
	for _, value := range values {
		fingerprint, err := protocol.ParseFingerprint(value)
		if err != nil {
			return nil, &Error{Code: ExitUsage, Message: expectFlag + ": " + err.Error() + nothingCreated, Err: err}
		}
		fingerprints = append(fingerprints, fingerprint)
	}
	return fingerprints, nil
}

// confirmKeys decides whether a secret may be encrypted for the public keys that the server returned for an email address.
// They must be among the fingerprints that are saved for the address or given with --expect-fingerprint. Without either, a
// user at a terminal can confirm all of them, which saves them. Nothing here says anything about the account.
func (a *App) confirmKeys(origin, email string, expected []string, keys *recipient.PublicKeys) error {
	saved, err := pinstore.Load(origin, email)
	if err != nil {
		return pinFileError(origin, email, "read", err, nothingCreated)
	}
	returned := make([]string, 0, keys.Len())
	for _, key := range keys.Texts() {
		returned = append(returned, protocol.Fingerprint(key))
	}
	if len(saved) == 0 && len(expected) == 0 {
		return a.confirmFirstKeys(origin, email, returned)
	}
	var unknown []string
	for _, fingerprint := range returned {
		if !slices.Contains(saved, fingerprint) && !slices.Contains(expected, fingerprint) {
			unknown = append(unknown, fingerprint)
		}
	}
	if len(unknown) == 0 {
		return nil
	}

	w := a.stderr()
	fmt.Fprintf(w, "Fingerprints that the server returned for %s and that are not known:\n", email)
	printFingerprints(w, unknown)
	message := "the server returned a public key for " + email + " that does not match "
	if len(saved) == 0 {
		message += expectFlag
	} else {
		fmt.Fprintln(w, "Saved fingerprints:")
		printFingerprints(w, saved)
		message += "the saved fingerprints"
	}
	message += nothingCreated + ". Compare the fingerprints with the recipient through another channel first."
	if len(saved) > 0 {
		message += fmt.Sprintf(" These commands show and delete the saved record:\n  secrex pin list%s\n  secrex pin delete %s%s",
			hostArg(origin), shellAddress(email, "<email>"), hostArg(origin))
	}
	return &Error{Code: ExitCrypto, Message: message}
}

func printFingerprints(w io.Writer, fingerprints []string) {
	for _, fingerprint := range fingerprints {
		fmt.Fprintf(w, "  %s\n", protocol.ShowFingerprint(fingerprint))
	}
}

// confirmFirstKeys asks about the keys of an address without a record, and saves them after y.
func (a *App) confirmFirstKeys(origin, email string, returned []string) error {
	in := a.interactiveInput()
	if in == nil || !isTerminalWriter(a.stderr()) {
		return &Error{
			Code: ExitUsage,
			Message: fmt.Sprintf("no fingerprint is saved for %s on this computer, and there is no terminal to confirm one%s; give each fingerprint with %s, or the public key with %s",
				email, nothingCreated, expectFlag, toKeyFlag),
		}
	}
	w := a.stderr()
	fmt.Fprintf(w, "No fingerprint is saved for %s on this computer. The server returned:\n", email)
	printFingerprints(w, returned)
	fmt.Fprintf(w, "Compare all of them with the recipient through another channel, such as a call.\n"+
		"The recipient sees them with 'secrex status', 'secrex key list', and at\n%s/public-keys.\n", origin)

	const question = "Does the recipient have all of these fingerprints? [y/N]: "
	var raw []byte
	var err error
	if a.menu {
		if !a.plainInput {
			fmt.Fprintln(w, "Esc: go back.")
		}
		raw, err = a.promptLine(in, question, false, false)
	} else {
		raw, err = ttyinput.ReadLine(in, w, question)
	}
	switch {
	case errors.Is(err, errBack):
		return err
	case errors.Is(err, ttyinput.ErrCanceled), errors.Is(err, ttyinput.ErrInputEnded), errors.Is(err, ttyinput.ErrLineTooLong):
		return &Error{Code: ExitUsage, Message: err.Error() + nothingCreated, Err: err}
	case err != nil:
		return &Error{Code: ExitFile, Message: "failed to read the answer" + nothingCreated, Err: err}
	}
	if answer := strings.ToLower(strings.TrimSpace(string(raw))); answer != "y" && answer != "yes" {
		return &Error{Code: ExitUsage, Message: "the fingerprints were not confirmed" + nothingCreated}
	}
	if err := pinstore.Save(origin, email, returned); err != nil {
		return pinFileError(origin, email, "save", err, nothingCreated)
	}
	fmt.Fprintln(w, "Fingerprints saved on this computer. 'secrex pin list' shows them.")
	return nil
}

func pinFileError(origin, email, action string, err error, consequence string) error {
	message := fmt.Sprintf("failed to %s the fingerprints for %s: %v%s", action, email, err, consequence)
	if errors.Is(err, pinstore.ErrCorrupt) {
		message += fmt.Sprintf("; 'secrex pin delete %s%s' deletes the damaged record", shellAddress(email, "<email>"), hostArg(origin))
	}
	return &Error{Code: ExitFile, Message: message, Err: err}
}

// runPin shows and deletes the saved fingerprints. It uses no network.
func (a *App) runPin(args []string) error {
	if len(args) == 0 {
		return &Error{Code: ExitUsage, Message: "pin requires a subcommand: list or delete (run 'secrex pin --help' for usage)"}
	}
	action := args[0]
	switch action {
	case "-h", "--help":
		a.printPinHelp(a.stdout())
		return nil
	case "list", "delete":
	default:
		return &Error{Code: ExitUsage, Message: "unknown pin subcommand (use list or delete)"}
	}
	fs := flag.NewFlagSet("pin "+action, flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	jsonOut := new(bool)
	if action == "list" {
		fs.BoolVar(jsonOut, "json", false, "")
	}
	flagArgs, positional := splitPositional(fs, args[1:])
	if err := parseFlags(fs, flagArgs, "pin "+action); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printPinHelp(a.stdout())
			return nil
		}
		return err
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}
	if action == "list" {
		if len(positional) > 0 {
			return &Error{Code: ExitUsage, Message: "pin list does not accept arguments"}
		}
		return a.pinList(origin, *jsonOut)
	}
	if len(positional) != 1 || protocol.ValidateEmail(positional[0]) != nil {
		return &Error{Code: ExitUsage, Message: "pin delete requires one plain email address, such as name@example.com; nothing was deleted"}
	}
	return a.pinDelete(origin, protocol.NormalizeEmail(positional[0]))
}

func (a *App) pinList(origin string, jsonOut bool) error {
	records, damaged, err := pinstore.List(origin)
	if err != nil {
		return &Error{Code: ExitFile, Message: "cannot read the saved fingerprints: " + err.Error(), Err: err}
	}
	w := a.stdout()
	switch {
	case jsonOut:
		if records == nil {
			records = []pinstore.Record{}
		}
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			Pins []pinstore.Record `json:"pins"`
		}{records}); err != nil {
			return &Error{Code: ExitFile, Message: "failed to write JSON output", Err: err}
		}
	case len(records) == 0:
		fmt.Fprintf(w, "No fingerprint is saved for %s on this computer.\n", hostOf(origin))
	default:
		for i, record := range records {
			if i > 0 {
				fmt.Fprintln(w)
			}
			fmt.Fprintf(w, "Email: %s\n", record.Email)
			printFingerprints(w, record.Fingerprints)
		}
	}
	if len(damaged) > 0 {
		return &Error{Code: ExitFile, Message: "these fingerprint records are damaged or cannot be read:\n  " + strings.Join(damaged, "\n  "), Err: pinstore.ErrCorrupt}
	}
	return nil
}

func (a *App) pinDelete(origin, email string) error {
	existed, err := pinstore.Delete(origin, email)
	if err != nil {
		return pinFileError(origin, email, "delete", err, "")
	}
	if !existed {
		fmt.Fprintf(a.stdout(), "No fingerprint is saved for %s on %s.\n", email, hostOf(origin))
		return nil
	}
	fmt.Fprintf(a.stdout(), "Saved fingerprints for %s on %s deleted from this computer.\n", email, hostOf(origin))
	return nil
}

func (a *App) printPinHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex pin list [--json] [--host <host>]
  secrex pin delete <email> [--host <host>]

Shows or deletes the public key fingerprints that this computer has saved for
'secrex send --to'. Does not contact the server.

Examples (replace EMAIL):
  secrex pin list
  secrex pin delete EMAIL

How 'secrex send --to' uses them:
  First send       At a terminal, shows the fingerprints that the server
                   returned. After y, they are saved. Without a terminal,
                   each one must be given with --expect-fingerprint, which
                   saves nothing
  Known keys       Sends without a question, also if a saved key is gone
  Any unknown key  Sends nothing. After 'secrex pin delete', the next send
                   is a first send again

  Each address on each host has a file of its own (0600) in secrex/pins in
  your configuration folder. If the file is damaged, nothing is sent.

Flags:
  --json         Write {"pins": [...]} to stdout. Each has origin, email, and
                 fingerprints (only for list)
  --host <host>  HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help

Exit codes:
  0  Done, also if nothing is saved
  2  Wrong flags or input
  6  A saved record is damaged, or cannot be read or deleted
`)
}

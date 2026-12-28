package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/tokenstore"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

// interactiveCommand opens the menu. No other spelling does.
const interactiveCommand = "-it"

// How a screen of the menu ends without a result.
var (
	errBack    = errors.New("back to the screen before")
	errSkip    = errors.New("this screen does not apply")
	errStopped = errors.New("stopped with Ctrl+C")
	// The next two lead back to the main menu.
	errDeclined = errors.New("not confirmed")
	errStay     = errors.New("shown")
)

// menu asks a user at a terminal for everything that a command needs, and then runs that command within this process.
// Until the user confirms, it writes no file and sends nothing, except for the lists that it shows. After an action that
// only shows something or changes the saved token, the menu goes on. After every other action, it ends.
type menu struct {
	a      *App
	ctx    context.Context
	in     *os.File
	w      io.Writer
	env    secretEnv
	origin string
	closed bool // whether origin is the closed-source server, the only one with accounts
	// ruleSet says that SECREX_OIDC_RULE was set. The menu does not use it.
	ruleSet bool
	// changed says that something was saved or deleted before the menu ended.
	changed bool
	// code is the exit code of the command that ends the menu.
	code int

	// refresh sets these from the environment and the saved token.
	mode       string // the line below the title
	full       bool   // whether there is an API token to use
	envToken   bool   // whether SECREX_TOKEN belongs to origin, so that the saved token is not used
	credential [sha256.Size]byte
	// sendOnly is the credential that is known to only send, or zero.
	sendOnly [sha256.Size]byte
}

// runInteractive checks everything before it reads the environment, a file, or the terminal.
func (a *App) runInteractive(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet(interactiveCommand, flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	if err := parseFlags(fs, args, interactiveCommand); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printInteractiveHelp(a.stdout())
			return ExitOK
		}
		return a.handleResult(err)
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return a.handleResult(&Error{Code: ExitUsage, Message: err.Error(), Err: err})
	}
	in := a.interactiveInput()
	if in == nil || !a.interactiveOutput() {
		fmt.Fprintf(a.stderr(), "error: secrex -it needs a terminal; see 'secrex --help'\n")
		return ExitUsage
	}

	a.menu, a.plainInput = true, os.Getenv("TERM") == "dumb"
	m := &menu{
		a: a, ctx: ctx, in: in, w: a.stderr(), env: takeSecretEnv(), origin: origin,
		closed: origin == protocol.DefaultOrigin, ruleSet: os.Getenv(oidcRuleEnv) != "",
	}
	// The rule is for GitHub Actions. Without it, every command uses the credential that the menu shows.
	_ = os.Unsetenv(oidcRuleEnv)
	switch err := m.main(); {
	case err == nil:
		return m.code
	case errors.Is(err, errStopped):
		fmt.Fprintf(m.w, "Stopped. %s.\n", strings.ToUpper(m.nothingDone()[:1])+m.nothingDone()[1:])
		return ExitInterrupted
	default:
		return a.handleResult(err)
	}
}

// nothingDone ends the message about an input that stopped.
func (m *menu) nothingDone() string {
	if m.changed {
		return "nothing else was done"
	}
	return "nothing was done"
}

func (m *menu) main() error {
	for {
		m.refresh()
		fmt.Fprintf(m.w, "\nSecrex %s - %s\n%s\n\n", version, hostOf(m.origin), m.mode)
		send := "With a password, a short code, or a public key"
		if m.full {
			send = "To an account, a short code, a password, or a public key"
		}
		fmt.Fprint(m.w, "  1) Send      "+send+"\n"+
			"  2) Receive   Open a secret, or wait for one\n"+
			"  3) Account   Status, API token, and keys\n"+
			"  4) More      Cancel a secret, or close a reading session\n"+
			"  q) Quit\n\n")
		choice, err := m.choose("1", "1234q", "")
		if errors.Is(err, errBack) {
			continue // there is no screen before this one
		}
		if err != nil {
			return err
		}
		if choice == "q" {
			return nil
		}
		err = map[string]func() error{"1": m.sendMenu, "2": m.receiveMenu, "3": m.accountMenu, "4": m.moreMenu}[choice]()
		switch {
		case errors.Is(err, errBack):
			continue
		case errors.Is(err, errDeclined):
			fmt.Fprintf(m.w, "Nothing was done.\n")
		case !errors.Is(err, errStay):
			return err
		}
		if _, err := m.line("\nPress Enter to continue. "); err != nil && !errors.Is(err, errBack) {
			return err
		}
	}
}

// refresh finds out which API token the commands use. It only reads the environment and the saved token, and sends
// nothing. A token that is set but cannot be used never leads to another one.
func (m *menu) refresh() {
	m.full, m.envToken, m.credential = false, false, [sha256.Size]byte{}
	if !m.closed {
		m.mode = "Mode: basic - accounts exist only on " + protocol.DefaultHost
		return
	}
	token, reason := "", ""
	if m.env.token != "" {
		owner, err := envTokenOwner()
		m.envToken = err == nil && owner == m.origin
		switch value := strings.TrimSpace(m.env.token); {
		case err != nil:
			reason = tokenHostEnv + " is not a valid host name"
		case m.envToken && !protocol.IsValidAPIToken(value):
			reason = tokenEnv + " is not a valid API token and is not used"
		case m.envToken:
			token, m.mode = value, "Mode: full - API token from "+tokenEnv+" (checked when used)"
		}
	}
	if token == "" && reason == "" {
		saved, err := tokenstore.Load(m.origin)
		switch {
		case errors.Is(err, tokenstore.ErrCorrupt), errors.Is(err, filesafe.ErrInputTooLarge):
			reason = "the saved API token file is damaged and is not used"
		case err != nil:
			reason = "the saved API token cannot be read"
		case saved == "" && m.ruleSet:
			reason = "no API token; this menu does not use " + oidcRuleEnv
		case saved == "":
			reason = "no API token on this computer (3 Account adds one)"
		default:
			token, m.mode = saved, "Mode: full - saved API token (checked when used)"
		}
	}
	if token == "" {
		m.mode = "Mode: basic - " + reason
	} else {
		m.full, m.credential = true, sha256.Sum256([]byte(token))
	}
	if m.sendOnly != m.credential {
		m.sendOnly = [sha256.Size]byte{}
	}
}

// canOnlySend reports whether the API token is known to have no access to the inbox and the public keys.
func (m *menu) canOnlySend() bool { return m.full && m.sendOnly == m.credential }

// needsFullToken says why a choice cannot be used with a token that can only send.
func (m *menu) needsFullToken() string {
	if m.canOnlySend() {
		return "this token can only send"
	}
	return ""
}

// observe learns from the result of a command whether the API token can only send.
func (m *menu) observe(err error) {
	var serverErr *client.ServerError
	if m.full && (m.a.sendOnlySeen || errors.As(err, &serverErr) && serverErr.StatusCode == 403 && serverErr.Code == "token_scope") {
		m.sendOnly = m.credential
	}
	m.a.sendOnlySeen = false
}

// menuItem is one choice in a list.
type menuItem struct {
	label string
	off   string // why it cannot be chosen, or ""
	run   func() error
}

// pick shows a list until a choice from it ends with something else than errBack.
func (m *menu) pick(title string, items ...menuItem) error {
	for {
		fmt.Fprintf(m.w, "\n%s\n", title)
		choices, off, standard := "", "", "b"
		for i, item := range items {
			number, note := strconv.Itoa(i+1), ""
			choices += number
			if item.off != "" {
				off, note = off+number, "  ("+item.off+")"
			} else if standard == "b" {
				standard = number
			}
			fmt.Fprintf(m.w, "  %s) %s%s\n", number, item.label, note)
		}
		fmt.Fprintln(m.w, "  b) Back")
		choice, err := m.choose(standard, choices, off)
		if err != nil {
			return err
		}
		if err := items[choice[0]-'1'].run(); !errors.Is(err, errBack) {
			return err
		}
	}
}

func (m *menu) receiveMenu() error {
	items := []menuItem{{"Open by ID or link", "", m.receive}, {"Wait with a short code", "", m.wait}}
	if m.full {
		items = append([]menuItem{{"Browse inbox", m.needsFullToken(), m.inbox}}, items...)
	}
	return m.pick("Receive", items...)
}

func (m *menu) accountMenu() error {
	switch {
	case !m.closed:
		return m.pick("Account",
			menuItem{"Create a local key pair", "", m.keygen},
			menuItem{"Check status", "", m.status})
	case !m.full:
		return m.pick("Account",
			menuItem{"Enter an API token", "", m.setToken},
			menuItem{"Connect with a setup code", "", m.init},
			menuItem{"Create a local key pair", "", m.keygen},
			menuItem{"Check status", "", m.status})
	}
	return m.pick("Account",
		menuItem{"Check status", "", m.status},
		menuItem{"Manage public keys", "", m.keys},
		menuItem{"API token", "", func() error {
			return m.pick("API token",
				menuItem{"Replace the saved token", "", m.setToken},
				menuItem{"Delete the saved token", "", m.deleteToken})
		}},
		menuItem{"Re-connect with a setup code", "", m.init})
}

func (m *menu) moreMenu() error {
	return m.pick("More",
		menuItem{"Cancel an unread secret", "", m.revoke},
		menuItem{"Close a saved reading session", "", m.end})
}

// run executes the command and keeps its exit code. It fails only with errBack, and nothing was done then.
func (m *menu) run(command func() error) error {
	fmt.Fprintln(m.w)
	err := command()
	if errors.Is(err, errBack) {
		return errBack
	}
	m.code = m.a.handleResult(err)
	return nil
}

// stay runs a command after which the menu goes on. Its result does not become the exit code of the menu. It fails with
// errBack if the user went back from something that the command asked for.
func (m *menu) stay(command func() error) error {
	fmt.Fprintln(m.w)
	err := command()
	if errors.Is(err, errBack) {
		return errBack
	}
	m.observe(err)
	if errors.Is(err, ttyinput.ErrCanceled) {
		return errStopped
	}
	m.a.handleResult(err)
	return errStay
}

// hostArgs returns the --host argument for a command of this package.
func (m *menu) hostArgs() []string {
	if m.closed {
		return nil
	}
	return []string{"--host=" + hostOf(m.origin)}
}

// template shows the same command as one line. It has placeholders for everything that the user typed.
func (m *menu) template(title string, words ...string) {
	if !m.closed {
		words = append(words, "--host HOST")
	}
	fmt.Fprintf(m.w, "\n%s (replace the words in capitals):\n  secrex %s\n", title, strings.Join(words, " "))
}

// walk shows one screen after the other. A screen that ends with errBack leads to the one before it that applies, and
// the first one to the menu that called walk.
func walk(screens ...func() error) error {
	step := 1
	for i := 0; i < len(screens); i += step {
		switch err := screens[i](); {
		case err == nil:
			step = 1
		case errors.Is(err, errBack):
			step = -1
		case !errors.Is(err, errSkip):
			return err
		}
		if i+step < 0 {
			return errBack
		}
	}
	return nil
}

// What the menu says above a field, and in place of it if the terminal does not pass on single keys.
const (
	fieldHint = "Backspace: delete a character. Esc: go back. Enter: continue."
	plainHint = "Enter alone goes back."
)

// showHint says how to leave the next field.
func (a *App) showHint() {
	hint := fieldHint
	if a.plainInput {
		hint = plainHint
	}
	fmt.Fprintln(a.stderr(), hint)
}

// promptLine reads one line in the menu. It fails with errBack after Esc. If the terminal does not pass on single keys,
// it sets plainInput. In a field, only Enter then does the same as Esc.
func (a *App) promptLine(in *os.File, prompt string, hidden, field bool) ([]byte, error) {
	raw, err := ttyinput.Prompt(in, a.stderr(), prompt, ttyinput.LineOptions{Hidden: hidden, Esc: !a.plainInput})
	if errors.Is(err, ttyinput.ErrNoTextInput) {
		a.plainInput = true
		if field {
			a.showHint()
		}
		raw, err = ttyinput.Prompt(in, a.stderr(), prompt, ttyinput.LineOptions{Hidden: hidden})
	}
	if errors.Is(err, ttyinput.ErrBack) || err == nil && field && a.plainInput && len(bytes.TrimSpace(raw)) == 0 {
		return nil, errBack
	}
	return raw, err
}

// line reads one visible line. It fails with errBack after Esc.
func (m *menu) line(prompt string) (string, error) {
	raw, err := m.a.promptLine(m.in, prompt, false, false)
	return m.answer(raw, err)
}

// field reads one visible value, in which b is a letter like any other. It returns "" for only Enter, unless that goes
// back. The caller shows the hint before.
func (m *menu) field(prompt string) (string, error) {
	raw, err := m.a.promptLine(m.in, prompt, false, true)
	return m.answer(raw, err)
}

// answer returns a typed line without the spaces around it.
func (m *menu) answer(raw []byte, err error) (string, error) {
	defer crypto.Wipe(raw)
	switch {
	case err == nil:
		return strings.TrimSpace(string(raw)), nil
	case errors.Is(err, errBack):
		return "", errBack
	case errors.Is(err, ttyinput.ErrCanceled):
		return "", errStopped
	case errors.Is(err, ttyinput.ErrInputEnded):
		return "", m.inputEnded(err)
	case errors.Is(err, ttyinput.ErrLineTooLong):
		return "", &Error{Code: ExitUsage, Message: err.Error() + "; " + m.nothingDone(), Err: err}
	}
	return "", &Error{Code: ExitFile, Message: "failed to read the input; " + m.nothingDone(), Err: err}
}

// optional asks for a value that can be left out, where Enter alone in a field goes back. keep shows the current value.
func (m *menu) optional(title, keep, enter, none, current string, ask func() (string, error)) (string, error) {
	for {
		fmt.Fprintf(m.w, "\n%s\n  1) Keep: %s\n  2) %s\n  3) %s\n  b) Back\n", title, keep, enter, none)
		choice, err := m.choose("1", "123", "")
		switch {
		case err != nil:
			return "", err
		case choice == "1":
			return current, nil
		case choice == "3":
			return "", nil
		}
		fmt.Fprintln(m.w)
		if value, err := ask(); !errors.Is(err, errBack) {
			return value, err
		}
	}
}

func (m *menu) inputEnded(err error) error {
	return &Error{Code: ExitUsage, Message: "input ended; " + m.nothingDone(), Err: err}
}

// choose asks for one of the characters in choices until one is typed. Those in off are shown, but cannot be used. Only
// Enter selects the default, which can be b.
func (m *menu) choose(standard, choices, off string) (string, error) {
	for {
		answer, err := m.line("Choose [" + standard + "]: ")
		if err != nil {
			return "", err
		}
		if answer == "" {
			answer = standard
		}
		answer = strings.ToLower(answer)
		switch {
		case answer == "b":
			return "", errBack
		case len(answer) == 1 && strings.Contains(off, answer):
			fmt.Fprintln(m.w, "This choice is not available here.")
		case len(answer) == 1 && strings.Contains(choices, answer):
			return answer, nil
		default:
			fmt.Fprintln(m.w, "Type one of the choices above.")
		}
	}
}

// yes asks a question. Every answer except y means no. Esc fails with errBack.
func (m *menu) yes(question string) (bool, error) {
	fmt.Fprintln(m.w)
	if !m.a.plainInput {
		fmt.Fprintln(m.w, "Esc: go back.")
	}
	answer, err := m.line(question + " [y/N]: ")
	answer = strings.ToLower(answer)
	return answer == "y" || answer == "yes", err
}

// confirm goes on only after y. Esc leads to the screen before, and everything else to the main menu.
func (m *menu) confirm(question string) error {
	yes, err := m.yes(question)
	if err == nil && !yes {
		return errDeclined
	}
	return err
}

// path makes a typed path absolute, and keeps it so that no later message shows it. A shell would have replaced ~ and
// removed quotes.
func (m *menu) path(typed string) string {
	path := typed
	if n := len(path); n >= 2 && (path[0] == '"' || path[0] == '\'') && path[n-1] == path[0] {
		path = path[1 : n-1]
	}
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + rest
		}
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	m.a.typedPaths = append(m.a.typedPaths, path)
	return path
}

// existing asks for the path of a file, or also of a folder, that exists. With optional, only Enter returns "".
func (m *menu) existing(prompt string, folders, optional bool) (string, error) {
	m.a.showHint()
	for {
		answer, err := m.field(prompt)
		if err != nil {
			return "", err
		}
		if answer == "" {
			if optional {
				return "", nil
			}
			fmt.Fprintln(m.w, "Type a path.")
			continue
		}
		path := m.path(answer)
		switch info, err := os.Stat(path); {
		case err != nil:
			fmt.Fprintln(m.w, "Nothing with this path can be read.")
		case info.IsDir() && !folders:
			fmt.Fprintln(m.w, "This is a folder, not a file.")
		default:
			return path, nil
		}
	}
}

// newFile asks for the path of a file that does not exist yet and is not other. With optional, only Enter returns "".
func (m *menu) newFile(prompt, other string, optional bool) (string, error) {
	m.a.showHint()
	for {
		answer, err := m.field(prompt)
		if err != nil {
			return "", err
		}
		if answer == "" {
			if optional {
				return "", nil
			}
			fmt.Fprintln(m.w, "Type a path.")
			continue
		}
		path := m.path(answer)
		_, err = filesafe.ValidatePrivateOutputPath(path)
		switch {
		case errors.Is(err, filesafe.ErrFileExists):
			fmt.Fprintln(m.w, "A file with this path exists already. Type another path.")
		case err != nil:
			fmt.Fprintln(m.w, "No new file can be created with this path.")
		case other != "" && strings.EqualFold(path, other):
			fmt.Fprintln(m.w, "This path is already used for the other file.")
		default:
			return path, nil
		}
	}
}

// hidePaths replaces the paths that were typed in the menu. Without the menu, it changes nothing.
func (a *App) hidePaths(text string) string {
	if a == nil || len(a.typedPaths) == 0 {
		return text
	}
	paths := make([]string, 0, 2*len(a.typedPaths))
	for _, path := range a.typedPaths {
		if filepath.Dir(path) == path {
			continue // the top of a drive or file system is a part of every other path
		}
		quoted := strconv.Quote(path)
		paths = append(paths, path, quoted[1:len(quoted)-1])
	}
	// A path can start with another one.
	sort.Slice(paths, func(i, j int) bool { return len(paths[i]) > len(paths[j]) })
	for _, path := range paths {
		text = strings.ReplaceAll(text, path, "(the path you typed)")
	}
	return text
}

// readHidden is ttyinput.ReadHidden. In the menu, it asks for a file with the value if the terminal cannot hide it. If
// nothing has been done yet, back is set, and the user can go back from the menu, which fails with errBack.
func (a *App) readHidden(f *os.File, prompt, value string, back bool) ([]byte, error) {
	read := func(prompt string, hidden bool) ([]byte, error) {
		return ttyinput.Prompt(f, a.stderr(), prompt, ttyinput.LineOptions{Hidden: hidden})
	}
	if a.menu && back {
		a.showHint()
		read = func(prompt string, hidden bool) ([]byte, error) { return a.promptLine(f, prompt, hidden, true) }
	}
	raw, err := read(prompt, true)
	inFile := a.menu && errors.Is(err, ttyinput.ErrNoHiddenInput)
	if inFile {
		raw, err = read("This terminal cannot hide what you type.\nPath of a file with "+value+": ", false)
	}
	if errors.Is(err, ttyinput.ErrInputEnded) {
		return nil, nil
	}
	if err != nil || !inFile {
		return raw, err
	}
	m := &menu{a: a}
	raw, err = filesafe.ReadLimitedInput(m.path(strings.TrimSpace(string(raw))), nil, maxControlFileBytes)
	if err != nil {
		return nil, err
	}
	return trimLineEnd(raw), nil
}

func (m *menu) status() error {
	env := m.env
	env.guest = !m.closed
	return m.stay(func() error { return m.a.runStatus(m.ctx, m.hostArgs(), env) })
}

// changeToken runs a command that saves or deletes the API token. The main menu then reads the token again.
func (m *menu) changeToken(command func() error) error {
	err := m.stay(func() error {
		err := command()
		m.changed = m.changed || err == nil
		return err
	})
	if errors.Is(err, errStay) && m.envToken {
		fmt.Fprintf(m.w, "Note: %s is set and is used before the saved token.\n", tokenEnv)
	}
	return err
}

func (m *menu) setToken() error {
	return m.changeToken(func() error { return m.a.tokenSet(m.origin) })
}

func (m *menu) deleteToken() error {
	if err := m.confirm("Delete the saved API token from this computer?"); err != nil {
		return err
	}
	return m.changeToken(func() error { return m.a.tokenDelete(m.origin) })
}

func (m *menu) init() error {
	sendOnly := false
	name := ""
	return walk(func() error {
		fmt.Fprint(m.w, "\nConnect this computer with a setup code from the website\n"+
			"  1) Send and receive: API token, key pair, and published public key\n"+
			"  2) Only send: API token (--send-only)\n"+
			"  b) Back\n")
		choice, err := m.choose("1", "12", "")
		sendOnly = choice == "2"
		return err
	}, func() (err error) {
		name, err = m.keyName("Name of this computer", name)
		return err
	}, func() error {
		question := "Connect this computer now? You type the setup code next."
		if m.env.setupCode.set {
			question = "Connect this computer now, with the setup code from " + setupCodeEnv + "?"
		}
		args := m.hostArgs()
		if sendOnly {
			args = append(args, "--send-only")
		}
		if name != "" {
			args = append(args, "--name="+name)
		}
		connect := func() error {
			err := m.a.runInit(m.ctx, args, m.env)
			if errors.Is(err, errBack) {
				return err
			}
			// A setup code works only once, so the next one is typed.
			m.env.setupCode = envValue{}
			var cliErr *Error
			if errors.As(err, &cliErr) && cliErr.Code != ExitUsage {
				m.changed = true // the token or the private key may be saved
			}
			if err == nil && sendOnly && !m.envToken {
				m.refresh()
				m.sendOnly = m.credential
			}
			return err
		}
		for {
			if err := m.confirm(question); err != nil {
				return err
			}
			if err := m.changeToken(connect); !errors.Is(err, errBack) {
				return err
			}
		}
	})
}

// keyName asks for a name that the server accepts, or returns "" if the server is to choose one.
func (m *menu) keyName(title, current string) (string, error) {
	const byServer = "chosen by the server"
	if !m.a.plainInput {
		fmt.Fprintln(m.w)
		return m.typedName(title + " (Enter: " + byServer + "): ")
	}
	keep := current
	if keep == "" {
		keep = byServer
	}
	return m.optional(title, keep, "Enter a name", "Let the server choose", current, func() (string, error) {
		return m.typedName(title + ": ")
	})
}

func (m *menu) typedName(prompt string) (string, error) {
	m.a.showHint()
	for {
		answer, err := m.field(prompt)
		if err != nil || answer == "" {
			return "", err
		}
		name, err := protocol.ParseAccountKeyName(answer)
		if err == nil {
			return name, nil
		}
		fmt.Fprintln(m.w, "A name has 1 to 64 characters, without control characters.")
	}
}

func (m *menu) keys() error {
	limited := m.needsFullToken()
	return m.pick("Public keys",
		menuItem{"List published keys", limited, m.listKeys},
		menuItem{"Publish this computer's public key", limited, m.publishKey},
		menuItem{"Create a key pair", "", m.keygen},
		menuItem{"Delete a published key", limited, m.deleteKey})
}

func (m *menu) keygen() error {
	publish := false
	name := ""
	return walk(func() (err error) {
		if !m.full || m.canOnlySend() {
			return errSkip
		}
		publish, err = m.yes("Also publish the public key for your account?")
		return err
	}, func() (err error) {
		if !publish {
			return errSkip
		}
		name, err = m.keyName("Name of the key", name)
		return err
	}, func() error {
		question := "Create a key pair now?"
		if publish {
			question = "Create a key pair and publish its public key now?"
		}
		if err := m.confirm(question); err != nil {
			return err
		}
		var args []string
		if publish {
			args = append(m.hostArgs(), "--publish")
			if name != "" {
				args = append(args, "--name="+name)
			}
		}
		return m.run(func() error { return m.a.runKeygen(m.ctx, args, m.env) })
	})
}

func (m *menu) listKeys() error {
	return m.stay(func() error { return m.a.runKey(m.ctx, append([]string{"list"}, m.hostArgs()...), m.env) })
}

func (m *menu) publishKey() error {
	name := ""
	return walk(func() (err error) {
		fmt.Fprintf(m.w, "\nPublish the public key of secrex/%s for your account\n", identityFileName)
		name, err = m.keyName("Name of the key", name)
		return err
	}, func() error {
		if err := m.confirm("Publish it now?"); err != nil {
			return err
		}
		args := append([]string{"publish"}, m.hostArgs()...)
		if name != "" {
			args = append(args, "--name="+name)
		}
		return m.run(func() error { return m.a.runKey(m.ctx, args, m.env) })
	})
}

// deleteKey lists the keys first.
func (m *menu) deleteKey() error {
	var keys []protocol.AccountKey
	var failure error
	shown := m.stay(func() error {
		token, err := m.a.accountToken(m.origin, m.env, "key delete", "; nothing was deleted")
		if err == nil {
			keys, err = m.a.client().ListAccountKeys(m.ctx, m.origin, token.value)
			if err != nil {
				err = accountKeyFailure(err, token, m.origin, "; nothing was deleted", "")
			}
		}
		failure = err
		return err
	})
	if failure != nil {
		return shown
	}
	if len(keys) == 0 {
		fmt.Fprintf(m.w, "No public key is published for your account on %s.\n", hostOf(m.origin))
		return errStay
	}
	const row = "%3s  %-20s  %-22s  %-16s  %s\n"
	var chosen protocol.AccountKey
	err := walk(func() error {
		fmt.Fprintf(m.w, row, "#", "ID", "NAME", "FINGERPRINT", "CREATED")
		for i, key := range keys {
			created, _, _ := strings.Cut(formatExpiryISO(key.CreatedAt), "T")
			fmt.Fprintf(m.w, row, strconv.Itoa(i+1), key.ID, shorten(cleanText(key.Name), 22), shorten(key.Fingerprint, 16), created)
		}
		fmt.Fprintln(m.w, "  b) Finish without deleting")
		i, err := m.number("Delete which one? Type its number, or b: ", len(keys))
		if err == nil {
			chosen = keys[i]
		}
		return err
	}, func() error {
		return m.confirm("The private key on this computer stays. Delete " + chosen.ID + "?")
	})
	if errors.Is(err, errBack) {
		fmt.Fprintln(m.w, "Nothing was deleted.")
		return errStay
	}
	if err != nil {
		return err
	}
	return m.run(func() error {
		return m.a.runKey(m.ctx, append(append([]string{"delete"}, m.hostArgs()...), chosen.ID), m.env)
	})
}

// number asks for the number of a row and returns its index. b goes back.
func (m *menu) number(prompt string, rows int) (int, error) {
	for {
		answer, err := m.line(prompt)
		if err != nil {
			return 0, err
		}
		if strings.EqualFold(answer, "b") {
			return 0, errBack
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= rows {
			return n - 1, nil
		}
		fmt.Fprintln(m.w, "Type a number from the list, or b.")
	}
}

func (m *menu) end() error {
	path := ""
	return walk(func() (err error) {
		fmt.Fprintln(m.w, "\nClose a saved reading session")
		path, err = m.existing("Path of the session file from 'secrex receive --session-out': ", false, false)
		return err
	}, func() error {
		if err := m.confirm("Close this session? The server deletes the secret."); err != nil {
			return err
		}
		if err := m.run(func() error { return m.a.runEnd(m.ctx, append(m.hostArgs(), "--session-file="+path)) }); err != nil {
			return err
		}
		if m.code == ExitOK {
			m.template("Template", "end --session-file FILE")
		}
		return nil
	})
}

func (m *menu) revoke() error {
	path := ""
	return walk(func() (err error) {
		fmt.Fprintln(m.w, "\nCancel an unread secret")
		path, err = m.existing("Path of the file with the cancel code: ", false, false)
		return err
	}, func() error {
		if err := m.confirm("Cancel it? Nobody can open it afterwards."); err != nil {
			return err
		}
		if err := m.run(func() error { return m.a.runRevoke(m.ctx, append(m.hostArgs(), "--revoke-file="+path)) }); err != nil {
			return err
		}
		if m.code == ExitOK {
			m.template("Template", "revoke --revoke-file REVOKE_FILE")
		}
		return nil
	})
}

// secretTarget is what the user pasted to open: an ID, or a link that may contain the password.
type secretTarget struct {
	id       string
	password []byte
}

func (m *menu) receive() error {
	if err := m.env.checkRemoved(); err != nil {
		return err
	}
	var target secretTarget
	defer func() { crypto.Wipe(target.password) }()
	out := ""
	return walk(func() (err error) {
		fmt.Fprintln(m.w, "\nOpen a secret")
		crypto.Wipe(target.password)
		target, err = m.askTarget()
		return err
	}, func() (err error) {
		fmt.Fprintf(m.w, "\nSecret: %s\n", target.id)
		out, err = m.destination()
		return err
	}, func() error {
		return m.open(target, out)
	})
}

// askTarget reads the ID or link without showing it, because a link can contain the password.
func (m *menu) askTarget() (secretTarget, error) {
	for {
		raw, err := m.a.readHidden(m.in, "Paste the ID or share link (input is hidden): ", "the ID or share link", true)
		if err == nil && raw == nil {
			return secretTarget{}, m.inputEnded(nil)
		}
		answer, err := m.answer(raw, err)
		if err != nil {
			return secretTarget{}, err
		}
		if crypto.IsValidID(answer) {
			return secretTarget{id: answer}, nil
		}
		link, err := protocol.ParseShareLink(answer)
		switch {
		case err != nil:
			fmt.Fprintln(m.w, "This is not a complete secret ID or share link.")
		case link.Origin != m.origin:
			fmt.Fprintln(m.w, "This link belongs to another server. For that one, start the menu with:\n  secrex -it --host HOST")
		default:
			return secretTarget{id: link.ID, password: []byte(link.FragmentPassword)}, nil
		}
	}
}

// destination returns the path of a new file for the text, or "" for the screen.
func (m *menu) destination() (string, error) {
	for {
		fmt.Fprint(m.w, "\nWhere should the text go?\n"+
			"  1) The screen\n"+
			"  2) A new file (0600)\n"+
			"  b) Back\n")
		choice, err := m.choose("1", "12", "")
		if err != nil || choice == "1" {
			return "", err
		}
		fmt.Fprintln(m.w)
		path, err := m.newFile("Path of the new file: ", "", false)
		if !errors.Is(err, errBack) {
			return path, err
		}
	}
}

// open confirms and opens one secret.
func (m *menu) open(target secretTarget, out string) error {
	if err := m.confirm("Open " + target.id + " now? It can be opened only once."); err != nil {
		return err
	}
	args, words := m.hostArgs(), []string{"receive SECREX_ID"}
	if out != "" {
		args, words = append(args, "--out="+out), append(words, "--out FILE")
	}
	env := m.env
	if len(target.password) > 0 {
		env.key, env.identity = envValue{}, envValue{} // the link has everything
	}
	if err := m.run(func() error { return m.a.receive(m.ctx, append(args, "--", target.id), env, target.password) }); err != nil {
		return err
	}
	if m.code == ExitOK {
		m.template("Template", words...)
	}
	return nil
}

func (m *menu) wait() error {
	expires, out := "", ""
	return walk(func() error {
		fmt.Fprint(m.w, "\nWait for a secret\n"+
			"How long should the code work?\n"+
			"  1) 15m\n"+
			"  2) 1h\n"+
			"  b) Back\n")
		choice, err := m.choose("1", "12", "")
		expires = map[string]string{"1": "15m", "2": "1h"}[choice]
		return err
	}, func() (err error) {
		out, err = m.destination()
		return err
	}, func() error {
		if err := m.confirm("Show the code and wait?"); err != nil {
			return err
		}
		args, words := append(m.hostArgs(), waitFlag, "--expires="+expires), []string{"receive --wait --expires " + expires}
		if out != "" {
			args, words = append(args, "--out="+out), append(words, "--out FILE")
		}
		// The command creates its own key for the new secret.
		env := m.env
		env.key, env.identity = envValue{}, envValue{}
		if err := m.run(func() error { return m.a.receive(m.ctx, args, env, nil) }); err != nil {
			return err
		}
		if m.code == ExitOK {
			m.template("Template", words...)
		}
		return nil
	})
}

// inbox lists what is waiting and can open one of the secrets.
func (m *menu) inbox() error {
	var items []protocol.InboxItem
	var failure error
	var now time.Time
	shown := m.stay(func() error {
		if failure = checkInboxToken(m.env); failure == nil {
			items, now, failure = m.a.waitingItems(m.ctx, m.origin, m.env)
		}
		return failure
	})
	if failure != nil {
		return shown
	}
	if len(items) == 0 {
		m.a.printInbox(m.origin, "", nil, 0, now)
		return errStay
	}
	const row = "%3s  %-22s  %-23s  %-7s  %-9s  %s\n"
	var chosen protocol.InboxItem
	out := ""
	err := walk(func() error {
		fmt.Fprintln(m.w, "Inbox - unread secrets for your account (nothing is opened)")
		fmt.Fprintf(m.w, row, "#", "ID", "FROM", "EXPIRES", "SIZE", "FILES")
		for i, item := range items {
			fmt.Fprintf(m.w, row, strconv.Itoa(i+1), item.ID, shorten(senderText(item), 23), remainingTime(item.ExpiresAt, now), sizeText(item.SizeBytes), filesText(item))
		}
		fmt.Fprintln(m.w, "  b) Finish without opening")
		i, err := m.number("Open one? Type its number, or b: ", len(items))
		if err == nil {
			chosen = items[i]
		}
		return err
	}, func() error {
		fmt.Fprintf(m.w, "\nSelected: %s from %s\n"+
			"  1) Open this one\n"+
			"  b) Back to the list\n", chosen.ID, shorten(senderText(chosen), maxSenderChars))
		_, err := m.choose("b", "1", "")
		return err
	}, func() (err error) {
		out, err = m.destination()
		return err
	}, func() error {
		return m.open(secretTarget{id: chosen.ID}, out)
	})
	if errors.Is(err, errBack) {
		fmt.Fprintln(m.w, "Nothing was opened.")
		return errStay
	}
	return err
}

func (a *App) printInteractiveHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex -it [--host <host>]

Opens a menu for people at a terminal:
  1 Send     To an account, a short code, a password, or a public key
  2 Receive  Open a secret, browse the inbox, or wait with a short code
  3 Account  Status, API token, and keys
  4 More     Cancel an unread secret, or close a saved reading session
  q Quit

Examples:
  # Menu for secrex.scaletag.top
  secrex -it
  # Menu for your own open-source server (replace HOST)
  secrex -it --host HOST

Basic and full mode:
  Basic  Without an API token, or with your own server. Send with a password,
         a short code, or a public key. Open and wait for secrets
  Full   With an API token for secrex.scaletag.top. Also send by email
         address, browse the inbox, and manage public keys

  The first screen shows the mode and the reason, without asking the server.
  In basic mode on secrex.scaletag.top, '3 Account' takes an API token or a
  setup code. The menu then goes on in full mode.

Sending in 3 steps:
  1  How will they open it? By email address (full mode), with a code from
     someone waiting now, with a password, or with their public key or GitHub
     username
  2  What do you send?
  3  Check and confirm: y sends, o changes options, b goes back
  The options are email, expiry, an attachment, and files for the cancel code
  and the password. A new password is shown once after sending, or saved to
  the file.

In the menu:
  Number, then Enter   Choose. Enter alone takes the choice in [brackets]
  b                    Go back, in a numbered list. In a field, b is a letter
  Esc                  Go back one screen, also from a field and typed text
  Backspace            Delete the last character of a field or of the line
  y                    Go on at [y/N]. Any other answer does nothing
  Ctrl+C               Stop

  With TERM=dumb, or if the terminal does not pass on single keys, Esc has no
  function. Enter alone then goes back from a field, and text comes from a
  file. A value that can be left out starts with a numbered list.
  While a secret is opened or waited for, Esc does not go back. Ctrl+C stops.

After an action:
  The menu goes on after: status, the list of keys, the inbox if nothing is
  opened, an API token saved or deleted, a setup code, and every action that
  you do not confirm.
  The menu ends with the exit code of the action after: send, open, wait,
  creating, publishing, or deleting a key, canceling a secret, and closing a
  session.

Flags:
  --host <host>  HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help

Exit codes:
  0    Quit, or the action succeeded
  2    Wrong arguments or input, no terminal, or the input ended
  3    Network error
  4    The server refused the request
  5    Decryption or key error
  6    Local file error
  7    Secret created, but its email was not sent or not confirmed
  130  Stopped with Ctrl+C in the menu or while waiting for a secret
`)
}

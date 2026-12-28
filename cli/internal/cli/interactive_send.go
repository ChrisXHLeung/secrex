package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/recipient"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

const menuTextPrompt = "\nType or paste the text. Nothing is sent until you confirm.\n" +
	"Press Ctrl+D twice if the cursor is not on a new line.\n" +
	"Ctrl+D: finish typing. Esc: go back.\n"

// recipientMode is a way to choose who can open a secret.
type recipientMode int

const (
	toPassword recipientMode = iota
	toAccount
	toCode
	toKeys
)

// sendPlan is what the user chose to send. A path is empty if it was not given.
type sendPlan struct {
	m       *menu
	mode    recipientMode
	started bool // whether mode is set

	email     string // for toAccount
	code      string // for toCode
	publicKey string // for toKeys: a key, or the path of a file with keys
	github    string // for toKeys

	text       []byte
	textFile   string
	attachment string

	emailID      bool   // --email
	emailTo      string // --email-to
	expires      string
	expirySet    bool // whether the user chose expires
	revokeFile   string
	passwordFile string // for toPassword
}

// sendMenu is the first of the three steps. Going back to it keeps what the user has chosen, as far as it still applies.
func (m *menu) sendMenu() error {
	p := &sendPlan{m: m}
	defer func() { crypto.Wipe(p.text) }()
	to := func(mode recipientMode) func() error {
		return func() error { return p.start(mode) }
	}
	password := menuItem{"Give them a password\n" +
		"     Secrex makes a password for you to share with them. No account needed.", "", to(toPassword)}
	code := menuItem{"Use a code from someone waiting now\n" +
		"     They run 'secrex receive --wait' and give you the code on their screen.", "", to(toCode)}
	keys := menuItem{"Use their public key or GitHub username\n" +
		"     Opens with their own private key (age or SSH). No account needed.", "", to(toKeys)}
	const title = "Step 1/3: How will they open it?"
	if !m.full {
		return m.pick(title, password, code, keys)
	}
	return m.pick(title, menuItem{"Send by email address (Secrex account or saved contact)\n" +
		"     Opens with their matching private key. Email sends them the ID.", "", to(toAccount)}, code, password, keys)
}

func (p *sendPlan) start(mode recipientMode) error {
	m := p.m
	if err := m.env.checkRemoved(); err != nil {
		return err
	}
	if !p.started || p.mode != mode {
		p.switchTo(mode)
	}
	if mode == toPassword {
		fmt.Fprint(m.w, "\nSend with a new password\n"+
			"A new password is made when you send. It is shown once after sending,\n"+
			"or saved to a file (Options). Give the recipient the ID and the password.\n")
	}
	return walk(p.askRecipient, p.askContent, p.check)
}

// switchTo clears the recipient, and the options that do not apply to the new way to send.
func (p *sendPlan) switchTo(mode recipientMode) {
	p.started, p.mode = true, mode
	p.email, p.code, p.publicKey, p.github = "", "", "", ""
	p.emailID = mode == toAccount
	if mode == toAccount || mode == toCode {
		p.emailTo = ""
	}
	if mode != toPassword {
		p.passwordFile = ""
	}
	switch {
	case mode == toAccount && (!p.expirySet || p.expires == "7d"): // 1 day is the longest for an account
		p.expires = "1d"
	case !p.expirySet:
		p.expires = "7d"
	}
}

func (p *sendPlan) askRecipient() (err error) {
	m := p.m
	switch p.mode {
	case toAccount:
		fmt.Fprintf(m.w, "\nSend by email address (%s)\n"+
			"For a Secrex account or a saved contact. They open it with their matching\n"+
			"private key. Email sends them the ID.\n", hostOf(m.origin))
		p.email, err = m.address("Recipient's account email: ", false)
	case toCode:
		p.code, err = m.waitCode()
	case toKeys:
		err = p.askKeys()
	default:
		err = errSkip
	}
	return err
}

func (p *sendPlan) askContent() error {
	m := p.m
	for {
		note, standard, off := "", "1", ""
		if m.a.plainInput {
			note, standard, off = "  (not available in this terminal)", "3", "1"
		}
		fmt.Fprintf(m.w, "\nStep 2/3: What do you send?\n"+
			"  1) Type or paste text%s\n"+
			"  2) A file or folder\n"+
			"  3) Text from a file\n"+
			"  b) Back\n", note)
		choice, err := m.choose(standard, "123", off)
		if err != nil {
			return err
		}
		crypto.Wipe(p.text)
		p.text, p.textFile, p.attachment = nil, "", ""
		switch choice {
		case "1":
			p.text, err = m.a.readTypedText(m.in, menuTextPrompt, true)
			var cliErr *Error
			switch {
			case err == nil:
				return nil
			case errors.Is(err, errBack):
				continue
			case errors.Is(err, ttyinput.ErrCanceled):
				return errStopped
			case errors.Is(err, ttyinput.ErrInputEnded):
				return m.inputEnded(err)
			case errors.Is(err, ttyinput.ErrNoTextInput):
				m.a.plainInput = true
				continue
			case errors.As(err, &cliErr) && cliErr.Code == ExitUsage: // no text, or too much
				fmt.Fprintf(m.w, "%s\n", err)
				continue
			}
			return err
		case "2":
			fmt.Fprintln(m.w)
			p.attachment, err = m.existing("Path of the file or folder (one; put several files in a folder): ", true, false)
		default:
			fmt.Fprintln(m.w)
			p.textFile, err = m.existing("Path of the text file: ", false, false)
		}
		if !errors.Is(err, errBack) {
			return err
		}
	}
}

func (p *sendPlan) hasText() bool { return p.text != nil || p.textFile != "" }

// address asks for one email address. With optional, only Enter returns "".
func (m *menu) address(prompt string, optional bool) (string, error) {
	m.a.showHint()
	for {
		answer, err := m.field(prompt)
		if err != nil || answer == "" && optional {
			return "", err
		}
		if protocol.ValidateEmail(answer) == nil {
			return protocol.NormalizeEmail(answer), nil
		}
		fmt.Fprintln(m.w, "Type one plain email address, such as name@example.com.")
	}
}

func (m *menu) waitCode() (string, error) {
	fmt.Fprintf(m.w, "\nSend to someone ready now\n"+
		"They run this command and give you the code on their screen:\n"+
		"  secrex receive --wait%s\n", hostArg(m.origin))
	m.a.showHint()
	for {
		answer, err := m.field("Code from their screen: ")
		if err != nil {
			return "", err
		}
		code, err := protocol.ParseWaitCode(answer)
		if err == nil {
			return code, nil
		}
		fmt.Fprintln(m.w, "A code has 12 letters and digits, such as ABCD-EFGH-2345.")
	}
}

func (p *sendPlan) askKeys() error {
	m := p.m
	for {
		fmt.Fprint(m.w, "\nUse their public key or GitHub username\n"+
			"  1) Enter their public key or choose a public-key file\n"+
			"  2) Enter their GitHub username to use their public SSH keys\n"+
			"  b) Back\n")
		choice, err := m.choose("1", "12", "")
		if err != nil {
			return err
		}
		p.publicKey, p.github = "", ""
		if choice == "1" {
			p.publicKey, err = m.publicKeyOrFile()
		} else {
			p.github, err = m.githubUser()
		}
		if !errors.Is(err, errBack) {
			return err
		}
	}
}

func (m *menu) publicKeyOrFile() (string, error) {
	fmt.Fprintln(m.w, "\nThey open it with the matching private key. No Secrex account needed.")
	m.a.showHint()
	for {
		answer, err := m.field("Their public key, or a file with one public key per line: ")
		if err != nil {
			return "", err
		}
		switch {
		case recipient.ContainsPrivateKey([]byte(answer)):
			fmt.Fprintln(m.w, "This is a private key. Type the public key.")
			continue
		case recipient.LooksLikeKey(answer):
			return answer, nil
		case answer != "":
			path := m.path(answer)
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path, nil
			}
		}
		fmt.Fprintln(m.w, "This is neither a public key nor the path of a file that can be read.")
	}
}

func (m *menu) githubUser() (string, error) {
	fmt.Fprintln(m.w, "\nSecrex uses their public Ed25519 or RSA SSH keys from GitHub.\n"+
		"They open it with a matching private key, not by signing in to GitHub.")
	m.a.showHint()
	for {
		answer, err := m.field("Their GitHub username: ")
		if err != nil {
			return "", err
		}
		if transport.IsValidGitHubUsername(answer) {
			return answer, nil
		}
		fmt.Fprintln(m.w, "A GitHub username has at most 39 letters, digits, hyphens, and underscores.")
	}
}

// check shows everything that was chosen, and sends only after y.
func (p *sendPlan) check() error {
	m := p.m
	for {
		p.show()
		answer, err := m.line("Choose [n]: ")
		if err != nil {
			return err
		}
		switch strings.ToLower(answer) {
		case "y", "yes":
			return p.send()
		case "o":
			if err := p.options(); err != nil {
				return err
			}
		case "b":
			return errBack
		case "", "n", "no", "q":
			fmt.Fprintln(m.w, "Nothing was sent.")
			return errStay
		default:
			fmt.Fprintln(m.w, "Type one of the choices above.")
		}
	}
}

func (p *sendPlan) show() {
	var content []string
	if p.text != nil {
		content = append(content, "text typed here")
	}
	if p.textFile != "" {
		content = append(content, "text from a file")
	}
	if p.attachment != "" {
		content = append(content, "a "+strings.ToLower(p.attachmentWord()))
	}
	to := map[recipientMode]string{
		toAccount: p.email, toCode: "the person waiting with the short code", toKeys: "public key",
		toPassword: "anyone with the ID and the new password",
	}[p.mode]
	if p.github != "" {
		to = "GitHub user " + p.github
	}
	email := "no"
	switch {
	case p.emailID:
		email = "the ID to this address (at most 10 emails in 24 hours)"
	case p.emailTo != "":
		email = "the ID to " + p.emailTo + " (at most 10 emails in 24 hours)"
	case p.mode == toAccount:
		email = "no. The secret waits only in their inbox"
	}
	w := p.m.w
	fmt.Fprintf(w, "\nStep 3/3: Check and confirm\n"+
		"  Host:         %s\n"+
		"  To:           %s\n"+
		"  Content:      %s\n"+
		"  Email:        %s\n"+
		"  Expires:      %s\n", hostOf(p.m.origin), to, strings.Join(content, " and "), email, p.expires)
	if p.mode == toPassword {
		password := "shown once after sending"
		if p.passwordFile != "" {
			password = "saved to a file"
		}
		fmt.Fprintf(w, "  Password:     %s\n", password)
	}
	if p.revokeFile != "" {
		fmt.Fprintln(w, "  Cancel code:  saved to a file")
	}
	fmt.Fprintln(w, "\n  y) Send now   o) Options   b) Back   n/q) Cancel")
}

// options changes what is seldom needed. It returns nil to go back to the check.
func (p *sendPlan) options() error {
	m := p.m
	for {
		account := ""
		switch {
		case !m.closed:
			account = protocol.DefaultHost + " only"
		case !m.full:
			account = "needs an API token"
		}
		emailID, emailTo, attachment, password := account, account, "", ""
		if account == "" && p.mode != toAccount {
			emailID = "only when you send by email address"
		}
		if account == "" && p.mode == toCode {
			emailTo = "not with a short code"
		}
		if !p.hasText() {
			attachment = "only together with text"
		}
		if p.mode != toPassword {
			password = "only when you send with a new password"
		}
		off := ""
		row := func(number, label, value, reason string) {
			if reason != "" {
				off, value = off+number, "("+reason+")"
			}
			fmt.Fprintf(m.w, "  %s) %-32s %s\n", number, label, value)
		}
		other := "no"
		if p.emailTo != "" {
			other = p.emailTo
		}
		fmt.Fprintln(m.w, "\nOptions")
		row("1", "Email the ID to the account", yesNo(p.emailID), emailID)
		row("2", "Email the ID to another address", other, emailTo)
		row("3", "When it expires", p.expires, "")
		row("4", "Attach a file or folder", yesNo(p.hasText() && p.attachment != ""), attachment)
		row("5", "Save a cancel code to a file", yesNo(p.revokeFile != ""), "")
		row("6", "Save the password to a file", yesNo(p.passwordFile != ""), password)
		fmt.Fprintln(m.w, "  b) Back to the check")
		choice, err := m.choose("b", "123456", off)
		if errors.Is(err, errBack) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := p.change(choice); err != nil && !errors.Is(err, errBack) {
			return err
		}
	}
}

// yesNo shows whether an option is on.
func yesNo(on bool) string {
	if on {
		return "yes"
	}
	return "no"
}

// change asks for the new value of one option. With errBack, the option stays as it was.
func (p *sendPlan) change(option string) error {
	m := p.m
	// value asks for a value with a prompt, or first with a list where only Enter goes back.
	value := func(title, prompt, enter, keep, current string, ask func(prompt string) (string, error)) (string, error) {
		if m.a.plainInput {
			return m.optional(title, keep, enter, "None", current, func() (string, error) { return ask(prompt + ": ") })
		}
		fmt.Fprintln(m.w)
		return ask(prompt + " (Enter for none): ")
	}
	switch option {
	case "1":
		p.emailID = !p.emailID
		if p.emailID && p.emailTo != "" {
			p.emailTo = ""
			fmt.Fprintln(m.w, "Option 2 is now off. Only one address gets the ID.")
		}
	case "2":
		keep := p.emailTo
		if keep == "" {
			keep = "no"
		}
		address, err := value("Email the ID to another address", "Email address", "Enter an email address", keep, p.emailTo,
			func(prompt string) (string, error) { return m.address(prompt, true) })
		if err != nil {
			return err
		}
		p.emailTo = address
		if address != "" && p.emailID {
			p.emailID = false
			fmt.Fprintln(m.w, "Option 1 is now off. Only one address gets the ID.")
		}
	case "3":
		return p.askExpiry()
	case "4":
		path, err := value("Attach a file or folder", "Path of the file or folder", "Enter a path", yesNo(p.attachment != ""), p.attachment,
			func(prompt string) (string, error) { return m.existing(prompt, true, true) })
		if err != nil {
			return err
		}
		p.attachment = path
	case "5":
		path, err := value("Save a cancel code to a file", "Path of a new file for the cancel code", "Enter a path", yesNo(p.revokeFile != ""), p.revokeFile,
			func(prompt string) (string, error) { return m.newFile(prompt, p.passwordFile, true) })
		if err != nil {
			return err
		}
		p.revokeFile = path
	default:
		path, err := value("Save the password to a file", "Path of a new file for the password", "Enter a path", yesNo(p.passwordFile != ""), p.passwordFile,
			func(prompt string) (string, error) { return m.newFile(prompt, p.revokeFile, true) })
		if err != nil {
			return err
		}
		p.passwordFile = path
	}
	return nil
}

func (p *sendPlan) askExpiry() error {
	values := []string{"7d", "1d", "1h", "15m"}
	if p.mode == toAccount {
		values = values[1:] // 1 day is the longest for an account
	}
	fmt.Fprint(p.m.w, "\nWhen does it expire if nobody opens it?\n")
	for i, value := range values {
		fmt.Fprintf(p.m.w, "  %d) %s\n", i+1, value)
	}
	fmt.Fprintln(p.m.w, "  b) Back")
	choice, err := p.m.choose("1", "1234"[:len(values)], "")
	if err == nil {
		p.expires, p.expirySet = values[choice[0]-'1'], true
	}
	return err
}

func (p *sendPlan) send() error {
	m := p.m
	args, words := p.command()
	env := m.env
	env.key = envValue{} // the user chose how the secret is encrypted
	env.guest = !m.full
	if err := m.run(func() error { return m.a.send(m.ctx, args, env, p.text) }); err != nil {
		return err
	}
	switch m.code {
	case ExitOK:
		m.template("Template for the same send", words...)
	case ExitEmail:
		m.template("Template for a new, separate send", words...)
	}
	return nil
}

// attachmentWord names the attachment in the template.
func (p *sendPlan) attachmentWord() string {
	if info, err := os.Stat(p.attachment); err == nil && info.IsDir() {
		return "FOLDER"
	}
	return "FILE"
}

// command returns the arguments for this process, and the words of the same command as a template.
func (p *sendPlan) command() (args, words []string) {
	args, words = p.m.hostArgs(), []string{"send"}
	add := func(flag, value, placeholder string) {
		if value != "" {
			args, words = append(args, flag+"="+value), append(words, flag+" "+placeholder)
		}
	}
	add(toFlag, p.email, "EMAIL")
	add(toCodeFlag, p.code, "CODE")
	add(toKeyFlag, p.publicKey, "KEYFILE")
	add(toGitHubFlag, p.github, "GITHUB_USER")
	if p.emailID {
		args, words = append(args, "--email"), append(words, "--email")
	}
	add("--email-to", p.emailTo, "EMAIL")
	add("--expires", p.expires, p.expires)
	if p.text != nil {
		words = append(words, "--message-file FILE")
	}
	add("--message-file", p.textFile, "FILE")
	if p.attachment != "" {
		add("--attach", p.attachment, p.attachmentWord())
	}
	add("--password-out", p.passwordFile, "PASSWORD_FILE")
	add("--revoke-out", p.revokeFile, "REVOKE_FILE")
	return args, words
}

// createdSecret is a new secret, and what else the output of the menu depends on.
type createdSecret struct {
	res            client.SendResult
	saved          savedOutputs
	saveErr        error
	passwordToFile bool
	revokeWanted   bool
	kind           keyKind
	token          sendToken
	emailTo        string
	inboxAttempted bool
	toEmail        bool // sent with --to
	toCode         bool // sent with --to-code
}

// finishSend shows the result in the menu. Unlike the output of 'secrex send', it shows a random password only once, and
// not at all if it was to be saved in a file. It never shows the cancel code or a path.
func (a *App) finishSend(ctx context.Context, s createdSecret) error {
	w := a.stdout()
	const saved = "saved to the file you chose (0600)"
	fmt.Fprintf(w, "Share URL:   %s\nExpires at:  %s\n", s.res.ShareURL, formatExpiryISO(s.res.ExpiresAt))
	lost := false
	if s.kind == randomPassword {
		password := s.res.Password
		switch {
		case s.saved.password:
			password = saved
		case s.passwordToFile:
			password, lost = "NOT SAVED. Nobody can open this secret", true
		}
		fmt.Fprintf(w, "Password:    %s\n", password)
	}
	cancelCode := "not saved"
	switch {
	case !s.res.Revocable:
		cancelCode = "unavailable on server"
	case s.saved.revoke:
		cancelCode = saved
	case s.revokeWanted:
		cancelCode = "NOT SAVED"
	}
	fmt.Fprintf(w, "Cancel code: %s\nSecret ID:   %s\n", cancelCode, s.res.ID)
	a.printInboxResult(s.inboxAttempted, s.toEmail, true)

	var err error
	if s.emailTo != "" {
		// With this kind, the messages are only about the ID.
		outcome := a.emailShare(ctx, s.res, s.emailTo, s.token, publicKeys, s.saveErr)
		a.printEmailOutcome(s.emailTo, outcome, publicKeys)
		err = outcome.err
		if lost {
			err = &Error{Code: ExitEmail, Message: "the secret was created, but the email was not sent: " + s.saveErr.Error(), Err: s.saveErr}
		} else if err != nil {
			fmt.Fprintln(a.stderr(), "\nThe secret was created. Give the recipient the ID above.")
		}
	} else if s.saveErr != nil {
		err = &Error{Code: ExitFile, Message: "the secret was created and has the ID above, but not everything was saved: " + s.saveErr.Error(), Err: s.saveErr}
	}
	if s.toEmail && s.emailTo == "" {
		fmt.Fprintln(w, "Email:       not sent")
	}
	if lost {
		return err
	}
	command := "secrex receive " + s.res.ID + hostArg(s.res.Origin)
	switch {
	case s.toCode:
		fmt.Fprintln(a.stderr(), "\nThe waiting 'secrex receive --wait' of the recipient receives the secret by itself.")
	case s.kind == randomPassword:
		fmt.Fprintf(a.stderr(), "\nThe recipient runs this command and types the password when asked:\n\n  %s\n\n"+
			"The ID, the link, and the email do not contain the password. The recipient needs it\nseparately.\n", command)
	default:
		fmt.Fprintf(a.stderr(), "\nThe recipient runs this command on the computer with the private key:\n\n  %s\n", command)
	}
	return err
}

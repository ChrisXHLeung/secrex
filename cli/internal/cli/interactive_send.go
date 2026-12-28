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

const menuTextPrompt = "\nType or paste the text, then press Ctrl+D to finish (twice if not on a new\nline) or Ctrl+C to cancel. Nothing is sent until you confirm.\n"

// The ways to choose who can open a secret, as numbered in the menu.
const (
	toAccount  = "1"
	toCode     = "2"
	toKeys     = "3"
	toPassword = "4"
)

// sendPlan is what the user chose to send. A path is empty if it was not given.
type sendPlan struct {
	m *menu
	// credential says whether an API token or rule can be used. Without one, the secret is sent as a guest.
	credential bool

	text       []byte
	textFile   string
	attachment string

	mode         string
	email        string // for toAccount
	code         string // for toCode
	publicKey    string // for toKeys: a key, or the path of a file with keys
	github       string // for toKeys
	passwordFile string // for toPassword

	emailID bool   // --email
	emailTo string // --email-to

	expires    string
	revokeFile string
}

func (m *menu) send() error {
	if err := m.env.checkRemoved(); err != nil {
		return err
	}
	// The same order as for 'secrex send', which fails with a credential that cannot be used.
	oidc, err := resolveOIDC(m.origin, "", false, m.env)
	if err != nil {
		return err
	}
	p := &sendPlan{m: m, credential: oidc != nil}
	if oidc == nil {
		token, err := m.a.resolveToken(m.origin, m.env.token, nothingCreated)
		if err != nil {
			return err
		}
		p.credential = token.value != ""
	}
	defer func() { crypto.Wipe(p.text) }()
	return walk(p.askContent, p.askAttachment, p.askRecipient, p.askEmail, p.askExpiry, p.askRevokeFile, p.confirm)
}

func (p *sendPlan) askContent() error {
	m := p.m
	for {
		typed, standard, off := "", "1", ""
		if m.noEditor {
			typed, standard, off = "  (not available in this terminal)", "2", "1"
		}
		fmt.Fprintf(m.w, "\nSend - what do you send?\n"+
			"  1) Text, typed here%s\n"+
			"  2) Text from a file\n"+
			"  3) A file or folder\n"+
			"  b) Back\n", typed)
		choice, err := m.choose(standard, "123", off)
		if err != nil {
			return err
		}
		crypto.Wipe(p.text)
		p.text, p.textFile, p.attachment = nil, "", ""
		switch choice {
		case "1":
			p.text, err = m.a.readTypedText(m.in, menuTextPrompt)
			var cliErr *Error
			switch {
			case err == nil:
				return nil
			case errors.Is(err, ttyinput.ErrCanceled):
				return errStopped
			case errors.Is(err, ttyinput.ErrInputEnded):
				return inputEndedError(err)
			case errors.Is(err, ttyinput.ErrNoTextInput):
				m.noEditor = true
				continue
			case errors.As(err, &cliErr) && cliErr.Code == ExitUsage: // no text, or too much
				fmt.Fprintf(m.w, "%s\n", err)
				continue
			}
			return err
		case "2":
			p.textFile, err = m.existing("Path of the text file: ", false, false)
		default:
			p.attachment, err = m.existing("Path of the file or folder (one; put several files in a folder): ", true, false)
		}
		if !errors.Is(err, errBack) {
			return err
		}
	}
}

func (p *sendPlan) hasText() bool { return p.text != nil || p.textFile != "" }

func (p *sendPlan) askAttachment() (err error) {
	if !p.hasText() {
		return errSkip
	}
	p.attachment, err = p.m.existing("Attach a file or folder too? (path, or Enter to skip): ", true, true)
	return err
}

func (p *sendPlan) askRecipient() error {
	m := p.m
	for {
		standard := toPassword
		if m.closed && p.credential {
			standard = toAccount
		}
		fmt.Fprint(m.w, "\nWho opens it?\n"+
			"  1) An account, by email address"+m.onlyClosed()+
			"  2) Someone waiting with a code from 'secrex receive --wait'\n"+
			"  3) Public keys: a key, a key file, or a GitHub user\n"+
			"  4) A new random password\n"+
			"  b) Back\n")
		choice, err := m.choose(standard, "1234", m.off(toAccount))
		if err != nil {
			return err
		}
		p.mode = choice
		p.email, p.code, p.publicKey, p.github, p.passwordFile, p.emailID, p.emailTo = "", "", "", "", "", false, ""
		switch choice {
		case toAccount:
			p.email, err = m.address("Email address of the account: ", false)
		case toCode:
			p.code, err = m.waitCode()
		case toKeys:
			err = p.askKeys()
		default:
			p.passwordFile, err = m.newFile("Path of a new file for the password (0600): ", p.revokeFile, false)
		}
		if !errors.Is(err, errBack) {
			return err
		}
	}
}

// address asks for one email address. With optional, only Enter returns "".
func (m *menu) address(prompt string, optional bool) (string, error) {
	for {
		answer, err := m.ask(prompt)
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
	for {
		answer, err := m.ask("Code shown by the recipient (for example ABCD-EFGH-2345): ")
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
		fmt.Fprint(m.w, "\n  1) Public key or key file\n"+
			"  2) GitHub user name\n"+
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
	for {
		answer, err := m.ask("Public key (age1..., ssh-ed25519 ...) or path of a key file: ")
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
	for {
		answer, err := m.ask("GitHub user name: ")
		if err != nil {
			return "", err
		}
		if transport.IsValidGitHubUsername(answer) {
			return answer, nil
		}
		fmt.Fprintln(m.w, "A GitHub user name has at most 39 letters, digits, hyphens, and underscores.")
	}
}

// askEmail asks whether the server emails the ID. Without a credential it cannot, and the user has to choose that no
// email is sent.
func (p *sendPlan) askEmail() (err error) {
	m := p.m
	p.emailID, p.emailTo = false, ""
	switch {
	case p.mode == toAccount && p.credential:
		fmt.Fprintf(m.w, "\nEmail the ID to %s?\n"+
			"  1) Yes (--email). The server sends at most 10 emails in 24 hours\n"+
			"  2) No email. The secret waits only in their 'secrex inbox'\n"+
			"  b) Back\n", p.email)
		choice, err := m.choose("1", "12", "")
		p.emailID = choice == "1"
		return err
	case p.mode == toAccount:
		fmt.Fprintf(m.w, "\nEmail the ID to %s?\n"+
			"  Not available: an email needs an API token. 'secrex init' or\n"+
			"  'secrex token set' saves one.\n"+
			"  1) No email. You give them the ID. It is not listed in their inbox\n"+
			"  b) Back\n", p.email)
		_, err := m.choose("b", "1", "")
		return err
	case p.mode != toCode && m.closed && p.credential:
		p.emailTo, err = m.address("\nEmail the ID to an address? (Enter to skip): ", true)
		return err
	}
	return errSkip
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
		p.expires = values[choice[0]-'1']
	}
	return err
}

func (p *sendPlan) askRevokeFile() (err error) {
	p.revokeFile, err = p.m.newFile("Save a revoke record to a new file? (path, or Enter to skip): ", p.passwordFile, true)
	return err
}

func (p *sendPlan) confirm() error {
	m := p.m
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
	to := map[string]string{
		toAccount: "account " + p.email, toCode: "the recipient waiting with a code", toKeys: "public keys",
		toPassword: "a new random password, saved to a file",
	}[p.mode]
	if p.github != "" {
		to = "public SSH keys of the GitHub user " + p.github
	}
	email := "no"
	switch {
	case p.emailID:
		email = "yes, to " + p.email
	case p.emailTo != "":
		email = "yes, to " + p.emailTo
	}
	revoke := "not saved"
	if p.revokeFile != "" {
		revoke = "saved to a file"
	}
	fmt.Fprintf(m.w, "\nReady to send:\n"+
		"  Server:         %s\n"+
		"  Content:        %s\n"+
		"  To:             %s\n"+
		"  Email:          %s\n"+
		"  Expires:        %s\n"+
		"  Revoke record:  %s\n", hostOf(m.origin), strings.Join(content, " and "), to, email, p.expires, revoke)
	if err := m.confirm("Send now?"); err != nil {
		return err
	}

	args, words := p.command()
	// The user chose how the secret is encrypted.
	env := m.env
	env.key = envValue{}
	m.run(func() error { return m.a.send(m.ctx, args, env, p.text) })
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
	revokeWanted   bool
	kind           keyKind
	token          sendToken
	emailTo        string
	inboxAttempted bool
	toEmail        bool // sent with --to
	toCode         bool // sent with --to-code
}

// finishSend shows the result in the menu. Unlike the output of 'secrex send', it has no password, no revoke code, and no
// path, whether or not they could be saved.
func (a *App) finishSend(ctx context.Context, s createdSecret) error {
	w := a.stdout()
	state := func(saved bool, otherwise string) string {
		if saved {
			return "saved to the file you chose (0600)"
		}
		return otherwise
	}
	fmt.Fprintf(w, "Share URL:   %s\nExpires at:  %s\n", s.res.ShareURL, formatExpiryISO(s.res.ExpiresAt))
	if s.kind == randomPassword {
		fmt.Fprintf(w, "Password:    %s\n", state(s.saved.password, "NOT SAVED. Nobody can open this secret"))
	}
	revoke := "not saved"
	switch {
	case !s.res.Revocable:
		revoke = "unavailable on server"
	case s.revokeWanted:
		revoke = state(s.saved.revoke, "NOT SAVED")
	}
	fmt.Fprintf(w, "Revoke code: %s\nSecret ID:   %s\n", revoke, s.res.ID)
	a.printInboxResult(s.inboxAttempted, s.toEmail, s.emailTo != "")

	var err error
	if s.emailTo != "" {
		outcome := a.emailShare(ctx, s.res, s.emailTo, s.token, s.kind, s.saveErr)
		// With this kind, the output is only the line about the email.
		a.printEmailOutcome(s.emailTo, outcome, publicKeys)
		err = outcome.err
		if err != nil && (s.kind != randomPassword || s.saved.password) {
			fmt.Fprintln(a.stderr(), "\nThe secret was created. Do not send it again. Give the recipient the ID above.")
		}
	} else if s.saveErr != nil {
		err = &Error{Code: ExitFile, Message: "the secret was created and has the ID above, but not everything was saved: " + s.saveErr.Error(), Err: s.saveErr}
	}
	if s.kind == randomPassword && !s.saved.password {
		return err
	}
	switch {
	case s.toCode:
		fmt.Fprintln(a.stderr(), "\nThe waiting 'secrex receive --wait' of the recipient receives the secret by itself.")
	case s.kind == randomPassword:
		fmt.Fprintf(a.stderr(), "\nThe recipient runs this command and types the password when asked:\n\n  secrex receive %s%s\n", s.res.ID, hostArg(s.res.Origin))
	default:
		fmt.Fprintf(a.stderr(), "\nThe recipient runs this command on the computer with the private key:\n\n  secrex receive %s%s\n", s.res.ID, hostArg(s.res.Origin))
	}
	return err
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
)

const (
	inboxNeedsToken = "secrex inbox requires an API token (sxt_); OIDC tokens (sxs_) cannot read inbox."

	// The table is at most 79 characters wide.
	inboxRow       = "%-22s  %-28s  %-7s  %-9s  %s\n"
	inboxFromChars = 28

	// soonExpired is the remaining time below which a secret is marked.
	soonExpired = 2 * time.Hour
)

func (a *App) runInbox(ctx context.Context, args []string, env secretEnv) error {
	fs := flag.NewFlagSet("inbox", flag.ContinueOnError)
	hostFlag := fs.String("host", protocol.DefaultHost, "")
	from := fs.String("from", "", "")
	jsonOut := fs.Bool("json", false, "")
	fs.Var(&refusedFlag{message: inboxNeedsToken}, strings.TrimLeft(oidcRuleFlag, "-"), "")
	if err := parseFlags(fs, args, "inbox"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printInboxHelp(a.stdout())
			return nil
		}
		return err
	}
	if _, set := os.LookupEnv(oidcRuleEnv); set || protocol.HasShortTokenPrefix(strings.TrimSpace(env.token)) {
		return &Error{Code: ExitUsage, Message: inboxNeedsToken}
	}
	filter := strings.TrimSpace(*from)
	if flagGiven(fs, "from") && filter == "" {
		return &Error{Code: ExitUsage, Message: "--from requires a part of the sender, such as sam@example.com, example.com, or owner/repo"}
	}
	origin, err := protocol.ValidateHost(*hostFlag)
	if err != nil {
		return &Error{Code: ExitUsage, Message: err.Error(), Err: err}
	}
	token, err := a.accountToken(origin, env, "inbox", "")
	if err != nil {
		return err
	}
	items, err := a.client().Inbox(ctx, origin, token.value)
	if err != nil {
		return accountKeyFailure(err, token, origin, retryHint(err), "")
	}

	now := time.Now()
	waiting := 0
	shown := make([]protocol.InboxItem, 0, len(items))
	for _, item := range items {
		if item.ExpiresAt <= now.UnixMilli() {
			continue
		}
		waiting++
		if filter == "" || matchesSender(item.From, filter) {
			shown = append(shown, item)
		}
	}
	if *jsonOut {
		return a.printInboxJSON(shown)
	}
	a.printInbox(origin, filter, shown, waiting, now)
	return nil
}

// matchesSender reports whether filter is in from, ignoring case, at the start or directly after "@", ".", or "/". A filter
// that itself starts with one of these can be anywhere. So example.com matches sam@example.com and sam@eu.example.com, but
// not sam@notexample.com.
func matchesSender(from, filter string) bool {
	const separators = "@./"
	from, filter = strings.ToLower(from), strings.ToLower(filter)
	if filter == "" {
		return true
	}
	for start := 0; start+len(filter) <= len(from); start++ {
		if strings.HasPrefix(from[start:], filter) &&
			(start == 0 || strings.IndexByte(separators, from[start-1]) >= 0 || strings.IndexByte(separators, filter[0]) >= 0) {
			return true
		}
	}
	return false
}

// printInboxJSON writes the items as they are. Characters that could control a terminal are written as \u codes, which
// mean the same in JSON.
func (a *App) printInboxJSON(items []protocol.InboxItem) error {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(protocol.InboxResponse{Items: items})
	if err == nil {
		var safe []byte
		for _, r := range out.String() {
			// All of these are in strings, except the line breaks and spaces of the format itself.
			if r == '\n' || !isHiddenRune(r) {
				safe = utf8.AppendRune(safe, r)
				continue
			}
			for _, unit := range utf16.Encode([]rune{r}) {
				safe = fmt.Appendf(safe, `\u%04x`, unit)
			}
		}
		_, err = a.stdout().Write(safe)
	}
	if err != nil {
		return &Error{Code: ExitFile, Message: "failed to write JSON output", Err: err}
	}
	return nil
}

func (a *App) printInbox(origin, filter string, items []protocol.InboxItem, waiting int, now time.Time) {
	w := a.stdout()
	host := hostArg(origin)
	switch {
	case waiting == 0:
		fmt.Fprintf(w, "No waiting items from authenticated senders.\n"+
			"Secrets sent anonymously, with --to-key, or with --to-code are not listed here. If you have an ID, run:\n\n  secrex receive <ID>%s\n", host)
		return
	case len(items) == 0:
		fmt.Fprintf(w, "No waiting items matching \"%s\". (%d waiting from other senders; run 'secrex inbox%s' to list all.)\n",
			cleanText(filter), waiting, host)
		return
	}
	fmt.Fprintf(w, inboxRow, "ID", "FROM", "EXPIRES", "SIZE", "FILES")
	for _, item := range items {
		files := "no"
		if item.HasAttachment {
			files = "yes"
		}
		from := cleanText(item.From)
		if from == "" {
			from = "-"
		}
		fmt.Fprintf(w, inboxRow, item.ID, shorten(from, inboxFromChars), remainingTime(item.ExpiresAt, now), sizeText(item.SizeBytes), files)
	}
	id, one := "<ID>", "one"
	if len(items) == 1 {
		id, one = items[0].ID, "it"
	}
	fmt.Fprintf(w, "\nTo open %s, run:\n\n  secrex receive %s%s\n", one, id, host)
}

// shorten cuts text that has more than limit characters.
func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-3]) + "..."
}

// remainingTime shows the time until expiresAt, which is after now, in its largest unit.
func remainingTime(expiresAt int64, now time.Time) string {
	const minute, hour, day = int64(60_000), int64(3_600_000), int64(86_400_000)
	left := expiresAt - now.UnixMilli()
	text := ""
	switch {
	case left < minute:
		text = "<1m"
	case left < hour:
		text = fmt.Sprintf("%dm", left/minute)
	case left < day:
		text = fmt.Sprintf("%dh", left/hour)
	case left < 100*day:
		text = fmt.Sprintf("%dd", left/day)
	default:
		text = ">99d"
	}
	if left < soonExpired.Milliseconds() {
		return "! " + text
	}
	return text
}

func sizeText(size int64) string {
	const kib, mib = 1 << 10, 1 << 20
	switch {
	case size < 0:
		return "-"
	case size < kib:
		return fmt.Sprintf("%d B", size)
	case size < mib:
		return fmt.Sprintf("%d KiB", (size+kib/2)/kib)
	case size < 1000*mib:
		return fmt.Sprintf("%.1f MiB", float64(size)/mib)
	}
	return ">999 MiB"
}

func (a *App) printInboxHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex inbox [--from <text>] [--json] [--host <host>]

Lists the unread secrets that senders with an account or a GitHub Actions rule sent to your account with
'secrex send --to <email>'. Nothing is opened or deleted. This works only with the closed-source server
secrex.scaletag.top, not with the open-source server.

Secrets that were sent without an account, with --to-key, or with --to-code are not listed. 'secrex receive <ID>'
opens every secret, listed or not.

It needs an API token: one saved with 'secrex init' or 'secrex token set', or the environment variable
SECREX_TOKEN. The short-lived tokens of GitHub Actions OIDC do not work.

Columns:
  ID       For 'secrex receive <ID>'
  FROM     The account or repository of the sender, cut off if it is long
  EXPIRES  Remaining time in minutes, hours, or days. "!" marks less than 2 hours
  SIZE     Size of the encrypted content
  FILES    Whether a file or folder is attached

Flags:
  --from <text>  Show only senders that have this text at the start, or directly after "@", ".", or "/". Upper
                 and lower case do not matter. example.com matches sam@example.com and sam@eu.example.com,
                 but not sam@notexample.com. @example.com matches only sam@example.com. owner/ matches every
                 repository of this owner
  --json         Write {"items": [{"id", "from", "sentAt", "expiresAt", "sizeBytes", "hasAttachment"}]} to
                 stdout, with times in milliseconds since 1970
  --host <host>  Secrex HTTPS host (default: secrex.scaletag.top)
  -h, --help     Show this help
`)
}

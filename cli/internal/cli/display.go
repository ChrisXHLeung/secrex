package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ChrisXHLeung/secrex/cli/internal/ttyinput"
)

// isTerminalWriter reports whether what is written to w appears on a user's screen.
func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && ttyinput.IsInteractive(f)
}

// isHiddenRune reports whether r is a control or format character, or a line or paragraph separator. Among them are all
// characters that change the direction of text.
func isHiddenRune(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
}

// cleanText makes a short text from the server, such as a name or an address, safe to show within a line.
func cleanText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if isHiddenRune(r) {
			return -1
		}
		return r
	}, s))
}

// visibleText replaces characters that could control the terminal or disguise the order of the text with
// codes such as \x1b and \u202e, and reports whether there were any. These are all control characters
// except tab, LF, and CRLF, and the bidirectional embeddings, overrides, and isolates. Joiners,
// variation selectors, and the marks U+200E, U+200F, and U+061C belong to normal text and are kept.
func visibleText(s string) (text []byte, changed bool) {
	// A replacement is at most four times as long, so the text is never copied to a larger buffer.
	text = make([]byte, 0, 4*len(s))
	for i, r := range s {
		switch {
		case r == '\t', r == '\n', r == '\r' && i+1 < len(s) && s[i+1] == '\n':
			text = append(text, byte(r))
		case r < 0x20, r == 0x7f:
			text = fmt.Appendf(text, `\x%02x`, r)
			changed = true
		case r >= 0x80 && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			text = fmt.Appendf(text, `\u%04x`, r)
			changed = true
		default:
			text = utf8.AppendRune(text, r)
		}
	}
	return text, changed
}

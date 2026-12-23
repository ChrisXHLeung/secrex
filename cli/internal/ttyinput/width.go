package ttyinput

import (
	"fmt"
	"unicode"
	"unicode/utf8"
)

const (
	joiner       = 0x200d // ZERO WIDTH JOINER
	textStyle    = 0xfe0e // VARIATION SELECTOR-15
	emojiStyle   = 0xfe0f // VARIATION SELECTOR-16
	softHyphen   = 0x00ad
	tabStop      = 8
	tabStopCells = "        "
)

// wide has the characters that take two cells: East_Asian_Width W and F, and Emoji_Presentation.
// Source: EastAsianWidth.txt and emoji/emoji-data.txt of Unicode 17.0.0. Characters of ambiguous width take one.
var wide = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x1100, 0x115f, 1}, {0x231a, 0x231b, 1}, {0x2329, 0x232a, 1}, {0x23e9, 0x23ec, 1}, {0x23f0, 0x23f0, 1},
		{0x23f3, 0x23f3, 1}, {0x25fd, 0x25fe, 1}, {0x2614, 0x2615, 1}, {0x2630, 0x2637, 1}, {0x2648, 0x2653, 1},
		{0x267f, 0x267f, 1}, {0x268a, 0x268f, 1}, {0x2693, 0x2693, 1}, {0x26a1, 0x26a1, 1}, {0x26aa, 0x26ab, 1},
		{0x26bd, 0x26be, 1}, {0x26c4, 0x26c5, 1}, {0x26ce, 0x26ce, 1}, {0x26d4, 0x26d4, 1}, {0x26ea, 0x26ea, 1},
		{0x26f2, 0x26f3, 1}, {0x26f5, 0x26f5, 1}, {0x26fa, 0x26fa, 1}, {0x26fd, 0x26fd, 1}, {0x2705, 0x2705, 1},
		{0x270a, 0x270b, 1}, {0x2728, 0x2728, 1}, {0x274c, 0x274c, 1}, {0x274e, 0x274e, 1}, {0x2753, 0x2755, 1},
		{0x2757, 0x2757, 1}, {0x2795, 0x2797, 1}, {0x27b0, 0x27b0, 1}, {0x27bf, 0x27bf, 1}, {0x2b1b, 0x2b1c, 1},
		{0x2b50, 0x2b50, 1}, {0x2b55, 0x2b55, 1}, {0x2e80, 0x2e99, 1}, {0x2e9b, 0x2ef3, 1}, {0x2f00, 0x2fd5, 1},
		{0x2ff0, 0x303e, 1}, {0x3041, 0x3096, 1}, {0x3099, 0x30ff, 1}, {0x3105, 0x312f, 1}, {0x3131, 0x318e, 1},
		{0x3190, 0x31e5, 1}, {0x31ef, 0x321e, 1}, {0x3220, 0x3247, 1}, {0x3250, 0xa48c, 1}, {0xa490, 0xa4c6, 1},
		{0xa960, 0xa97c, 1}, {0xac00, 0xd7a3, 1}, {0xf900, 0xfaff, 1}, {0xfe10, 0xfe19, 1}, {0xfe30, 0xfe52, 1},
		{0xfe54, 0xfe66, 1}, {0xfe68, 0xfe6b, 1}, {0xff01, 0xff60, 1}, {0xffe0, 0xffe6, 1},
	},
	R32: []unicode.Range32{
		{0x16fe0, 0x16fe4, 1}, {0x16ff0, 0x16ff6, 1}, {0x17000, 0x18cd5, 1}, {0x18cff, 0x18d1e, 1},
		{0x18d80, 0x18df2, 1}, {0x1aff0, 0x1aff3, 1}, {0x1aff5, 0x1affb, 1}, {0x1affd, 0x1affe, 1},
		{0x1b000, 0x1b122, 1}, {0x1b132, 0x1b132, 1}, {0x1b150, 0x1b152, 1}, {0x1b155, 0x1b155, 1},
		{0x1b164, 0x1b167, 1}, {0x1b170, 0x1b2fb, 1}, {0x1d300, 0x1d356, 1}, {0x1d360, 0x1d376, 1},
		{0x1f004, 0x1f004, 1}, {0x1f0cf, 0x1f0cf, 1}, {0x1f18e, 0x1f18e, 1}, {0x1f191, 0x1f19a, 1},
		{0x1f1e6, 0x1f202, 1}, {0x1f210, 0x1f23b, 1}, {0x1f240, 0x1f248, 1}, {0x1f250, 0x1f251, 1},
		{0x1f260, 0x1f265, 1}, {0x1f300, 0x1f320, 1}, {0x1f32d, 0x1f335, 1}, {0x1f337, 0x1f37c, 1},
		{0x1f37e, 0x1f393, 1}, {0x1f3a0, 0x1f3ca, 1}, {0x1f3cf, 0x1f3d3, 1}, {0x1f3e0, 0x1f3f0, 1},
		{0x1f3f4, 0x1f3f4, 1}, {0x1f3f8, 0x1f43e, 1}, {0x1f440, 0x1f440, 1}, {0x1f442, 0x1f4fc, 1},
		{0x1f4ff, 0x1f53d, 1}, {0x1f54b, 0x1f54e, 1}, {0x1f550, 0x1f567, 1}, {0x1f57a, 0x1f57a, 1},
		{0x1f595, 0x1f596, 1}, {0x1f5a4, 0x1f5a4, 1}, {0x1f5fb, 0x1f64f, 1}, {0x1f680, 0x1f6c5, 1},
		{0x1f6cc, 0x1f6cc, 1}, {0x1f6d0, 0x1f6d2, 1}, {0x1f6d5, 0x1f6d8, 1}, {0x1f6dc, 0x1f6df, 1},
		{0x1f6eb, 0x1f6ec, 1}, {0x1f6f4, 0x1f6fc, 1}, {0x1f7e0, 0x1f7eb, 1}, {0x1f7f0, 0x1f7f0, 1},
		{0x1f90c, 0x1f93a, 1}, {0x1f93c, 0x1f945, 1}, {0x1f947, 0x1f9ff, 1}, {0x1fa70, 0x1fa7c, 1},
		{0x1fa80, 0x1fa8a, 1}, {0x1fa8e, 0x1fac6, 1}, {0x1fac8, 0x1fac8, 1}, {0x1facd, 0x1fadc, 1},
		{0x1fadf, 0x1faea, 1}, {0x1faef, 0x1faf8, 1}, {0x20000, 0x2fffd, 1}, {0x30000, 0x3fffd, 1},
	},
}

// visibleFormats are format characters that are not invisible.
var visibleFormats = &unicode.RangeTable{
	R16: []unicode.Range16{
		{softHyphen, softHyphen, 1}, {0x0600, 0x0605, 1}, {0x06dd, 0x06dd, 1}, {0x070f, 0x070f, 1},
		{0x0890, 0x0891, 1}, {0x08e2, 0x08e2, 1},
	},
	R32:         []unicode.Range32{{0x110bd, 0x110bd, 1}, {0x110cd, 0x110cd, 1}, {0x13430, 0x1343f, 1}},
	LatinOffset: 1,
}

// isEscaped reports whether char would control the terminal or disguise the order of the text. It is shown as a
// code, as in received texts.
func isEscaped(char rune) bool {
	return char >= 0x80 && char <= 0x9f || char >= 0x2028 && char <= 0x202e || char >= 0x2066 && char <= 0x2069
}

// isInvisible reports whether char never shows anything of its own.
func isInvisible(char rune) bool {
	return unicode.In(char, unicode.Cf, unicode.Variation_Selector) && !unicode.Is(visibleFormats, char) || char == 0x034f
}

// isMark reports whether char takes no cell, because it is drawn on the character before it: combining marks, and
// the vowels and final consonants of decomposed Hangul syllables.
func isMark(char rune) bool {
	return unicode.In(char, unicode.Mn, unicode.Me) || char >= 0x1160 && char <= 0x11ff || char >= 0xd7b0 && char <= 0xd7ff
}

func isPictograph(char rune) bool {
	return char >= 0x2190 && char <= 0x2bff || char >= 0x1f000 && char <= 0x1faff
}

func isSkinTone(char rune) bool {
	return char >= 0x1f3fb && char <= 0x1f3ff
}

func isRegional(char rune) bool {
	return char >= 0x1f1e6 && char <= 0x1f1ff
}

// joins reports whether char is shown as a part of the symbol before it. Both are then deleted together, because no
// terminal can take back only the last part.
func joins(symbol []byte, char rune) bool {
	first, size := utf8.DecodeRune(symbol)
	if first == utf8.RuneError && size == 1 || first < 0x20 || first == 0x7f || isEscaped(first) || isInvisible(first) {
		return false
	}
	switch {
	case isEscaped(char):
		return false
	case isInvisible(char), isMark(char), unicode.Is(unicode.Mc, char):
		return true
	case isRegional(char):
		return isRegional(first) && size == len(symbol)
	case !isPictograph(char):
		return false
	}
	last, size := utf8.DecodeLastRune(symbol)
	if isSkinTone(char) {
		if last == emojiStyle {
			last, _ = utf8.DecodeLastRune(symbol[:len(symbol)-size])
		}
		return isPictograph(last)
	}
	return last == joiner
}

// cellsOf returns the most cells that a symbol takes on the screen. Terminals disagree about emoji that are made of
// several characters: some show one emoji, others all the parts next to each other. unsure reports such a symbol.
func cellsOf(symbol []byte) (cells int, unsure bool) {
	last := 0 // the cells of the character before
	for i, char := range string(symbol) {
		n := 0
		switch {
		case char == emojiStyle:
			if last == 1 {
				n = 1
				unsure = true
			}
		case char == textStyle, char == joiner:
			unsure = true
		case isInvisible(char):
		case unicode.Is(unicode.Mc, char), unicode.Is(visibleFormats, char):
			n = 1
			unsure = true
		case isMark(char):
			if i == 0 {
				n = 1 // drawn on a space
			}
		case unicode.Is(wide, char):
			n = 2
			unsure = unsure || isRegional(char) || i > 0
		default:
			n = 1
		}
		cells += n
		if n > 0 {
			last = n
		}
	}
	return cells, unsure
}

// drawing turns a line into what is written to the screen, and follows the cursor.
//
// After a full row, most terminals leave the cursor in the last column until the next character arrives. col is then
// equal to width.
type drawing struct {
	width  int // of the screen; 0 if it is not known, and the line then counts as a single row
	row    int
	col    int
	unsure bool // the row has symbols that may take fewer cells than col says
	// lastRow keeps only the output for the row with the cursor.
	lastRow bool
	out     []byte
}

func (d *drawing) write(text []byte) {
	d.out = appendWiping(d.out, text...)
}

// column moves the cursor to where it should be in a row with unsure symbols, so that the row ends as calculated.
func (d *drawing) column() {
	d.write(fmt.Appendf(nil, "\x1b[%dG", d.col+1))
}

// block draws text that takes the given number of cells and is never split between two rows.
func (d *drawing) block(text []byte, cells int, unsure bool) {
	if d.width > 0 {
		end := d.col + cells
		switch {
		case d.col > 0 && (end > d.width || unsure && end == d.width):
			// The terminal breaks the row by itself.
			if d.unsure && d.col < d.width {
				d.column()
			}
			if unsure {
				// This may be too narrow for that. It also never fills a row, so that the next break is certain.
				for ; d.col < d.width; d.col++ {
					d.write([]byte(" "))
				}
			}
			d.row++
			d.col = 0
			d.unsure = false
			if d.lastRow {
				clear(d.out)
				d.out = d.out[:0]
			}
		case d.unsure && end == d.width:
			d.column()
		}
	}
	d.write(text)
	d.col += cells
	if d.width > 0 {
		d.col = min(d.col, d.width)
	}
	d.unsure = d.unsure || unsure
}

func (d *drawing) symbol(symbol []byte) {
	first, size := utf8.DecodeRune(symbol)
	switch {
	case first >= 0x20 && first < 0x7f && size == len(symbol):
		d.block(symbol, 1, false)
	case first == '\t':
		// Spaces, because a real tab stops in the last column.
		col := d.col
		if d.width > 0 && col >= d.width {
			col = 0
		}
		n := tabStop - col%tabStop
		if d.width > 0 {
			n = min(n, d.width-col)
		}
		d.block([]byte(tabStopCells[:n]), n, false)
	case first < 0x20, first == 0x7f:
		d.code([]byte{'^', byte(first) ^ 0x40})
	case first == utf8.RuneError && size == 1:
		d.code(fmt.Appendf(nil, `\x%02x`, symbol[0]))
	case isEscaped(first):
		d.code(fmt.Appendf(nil, `\u%04x`, first))
	case isInvisible(first):
	default:
		shown := make([]byte, 0, len(symbol)+1)
		defer func() { clear(shown[:cap(shown)]) }()
		if isMark(first) || unicode.Is(unicode.Mc, first) {
			shown = append(shown, ' ')
		}
		for _, char := range string(symbol) {
			// Not every terminal hides the other invisible characters.
			if !isInvisible(char) || char == joiner || unicode.Is(unicode.Variation_Selector, char) || char >= 0xe0020 && char <= 0xe007f {
				shown = utf8.AppendRune(shown, char)
			}
		}
		cells, unsure := cellsOf(symbol)
		d.block(shown, cells, unsure)
	}
}

// code draws ASCII characters, which can be split between two rows.
func (d *drawing) code(text []byte) {
	for i := range text {
		d.block(text[i:i+1], 1, false)
	}
	clear(text)
}

// appendWiping appends like append, but leaves no old copy behind when the buffer grows.
func appendWiping(buf []byte, text ...byte) []byte {
	if len(buf)+len(text) > cap(buf) {
		grown := make([]byte, len(buf), 2*(len(buf)+len(text)))
		copy(grown, buf)
		clear(buf)
		buf = grown
	}
	return append(buf, text...)
}

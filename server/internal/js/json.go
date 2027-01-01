package js

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Object is an object of JSON. Its fields keep their order, and their names are case-sensitive, in contrast to structs
// with encoding/json.
type Object struct {
	names  []string
	values map[string]any
}

type omit struct{}

// Omit as a value leaves out the field, like undefined.
var Omit = omit{}

// Obj makes an object of names and values in turn.
func Obj(pairs ...any) *Object {
	object := &Object{values: make(map[string]any, len(pairs)/2)}
	for i := 0; i < len(pairs); i += 2 {
		object.Set(pairs[i].(string), pairs[i+1])
	}
	return object
}

// If returns the value, or Omit if it is not wanted.
func If(wanted bool, value any) any {
	if wanted {
		return value
	}
	return Omit
}

// Set keeps the place of a field that exists already.
func (o *Object) Set(name string, value any) {
	if value == any(Omit) {
		return
	}
	if _, ok := o.values[name]; !ok {
		o.names = append(o.names, name)
	}
	o.values[name] = value
}

func (o *Object) Get(name string) (any, bool) {
	value, ok := o.values[name]
	return value, ok
}

func (o *Object) Has(name string) bool {
	_, ok := o.values[name]
	return ok
}

// Len is the number of fields.
func (o *Object) Len() int { return len(o.names) }

// Without returns a copy without these fields.
func (o *Object) Without(names ...string) *Object {
	rest := Obj()
	for _, name := range o.names {
		if !slices.Contains(names, name) {
			rest.Set(name, o.values[name])
		}
	}
	return rest
}

// Text returns a field that is a string.
func (o *Object) Text(name string) (string, bool) {
	value, ok := o.values[name].(string)
	return value, ok
}

// Stringify writes a value made of bool, int64, string and *Object, as JSON.stringify() does: nothing is escaped that need
// not be.
func Stringify(value any) []byte {
	return appendJSON(nil, value)
}

func appendJSON(out []byte, value any) []byte {
	switch value := value.(type) {
	case bool:
		return strconv.AppendBool(out, value)
	case int64:
		return strconv.AppendInt(out, value, 10)
	case string:
		return appendString(out, value)
	case *Object:
		out = append(out, '{')
		for i, name := range value.names {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(appendString(out, name), ':')
			out = appendJSON(out, value.values[name])
		}
		return append(out, '}')
	}
	panic(fmt.Sprintf("js: %T has no form in JSON", value))
}

func appendString(out []byte, s string) []byte {
	const digits = "0123456789abcdef"
	out = append(out, '"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"', c == '\\':
			out = append(out, '\\', c)
		case c >= 0x20:
			out = append(out, c)
		case strings.IndexByte("\b\f\n\r\t", c) >= 0:
			out = append(out, '\\', "bfnrt"[strings.IndexByte("\b\f\n\r\t", c)])
		default:
			out = append(out, '\\', 'u', '0', '0', digits[c>>4], digits[c&15])
		}
	}
	return append(out, '"')
}

// ErrSyntax is the only error of Parse. It does not repeat any of the text.
var ErrSyntax = errors.New("invalid JSON")

// Parse reads what JSON.parse() accepts. Values are nil, bool, float64, string, []any and *Object. Of fields with the same
// name, the last one counts. It does not recurse, so that deep nesting cannot use up the stack.
func Parse(text string) (any, error) {
	p := parser{text: text}
	type level struct {
		object *Object
		list   []any
		name   string
	}
	var open []level
	for {
		// A value starts here.
		p.space()
		var value any
		switch p.peek() {
		case '{':
			p.pos++
			p.space()
			if p.take('}') {
				value = Obj()
				break
			}
			name, err := p.name()
			if err != nil {
				return nil, err
			}
			open = append(open, level{object: Obj(), name: name})
			continue
		case '[':
			p.pos++
			p.space()
			if p.take(']') {
				value = []any{}
				break
			}
			open = append(open, level{})
			continue
		default:
			var err error
			if value, err = p.scalar(); err != nil {
				return nil, err
			}
		}
		// The value is complete. It can complete the levels around it.
		for {
			p.space()
			if len(open) == 0 {
				if p.pos != len(p.text) {
					return nil, ErrSyntax
				}
				return value, nil
			}
			top := &open[len(open)-1]
			if top.object != nil {
				top.object.Set(top.name, value)
				if p.take(',') {
					p.space()
					name, err := p.name()
					if err != nil {
						return nil, err
					}
					top.name = name
					break
				}
				if !p.take('}') {
					return nil, ErrSyntax
				}
				value = top.object
			} else {
				top.list = append(top.list, value)
				if p.take(',') {
					break
				}
				if !p.take(']') {
					return nil, ErrSyntax
				}
				value = top.list
			}
			open = open[:len(open)-1]
		}
	}
}

type parser struct {
	text string
	pos  int
}

func (p *parser) peek() byte {
	if p.pos < len(p.text) {
		return p.text[p.pos]
	}
	return 0
}

func (p *parser) take(c byte) bool {
	if p.peek() != c {
		return false
	}
	p.pos++
	return true
}

func (p *parser) space() {
	for p.pos < len(p.text) {
		switch p.text[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

// The name of a field, and the colon.
func (p *parser) name() (string, error) {
	name, err := p.string()
	if err != nil {
		return "", err
	}
	p.space()
	if !p.take(':') {
		return "", ErrSyntax
	}
	return name, nil
}

func (p *parser) scalar() (any, error) {
	switch c := p.peek(); {
	case c == '"':
		return p.string()
	case c == '-' || '0' <= c && c <= '9':
		return p.number()
	}
	for _, word := range []struct {
		text  string
		value any
	}{{"true", true}, {"false", false}, {"null", nil}} {
		if len(p.text)-p.pos >= len(word.text) && p.text[p.pos:p.pos+len(word.text)] == word.text {
			p.pos += len(word.text)
			return word.value, nil
		}
	}
	return nil, ErrSyntax
}

func (p *parser) digits() bool {
	start := p.pos
	for c := p.peek(); '0' <= c && c <= '9'; c = p.peek() {
		p.pos++
	}
	return p.pos > start
}

func (p *parser) number() (any, error) {
	start := p.pos
	p.take('-')
	if !p.take('0') && !p.digits() {
		return nil, ErrSyntax
	}
	if p.take('.') && !p.digits() {
		return nil, ErrSyntax
	}
	if p.take('e') || p.take('E') {
		if !p.take('+') {
			p.take('-')
		}
		if !p.digits() {
			return nil, ErrSyntax
		}
	}
	// Out of range is infinite, as in JavaScript.
	value, _ := strconv.ParseFloat(p.text[start:p.pos], 64)
	return value, nil
}

func (p *parser) string() (string, error) {
	if !p.take('"') {
		return "", ErrSyntax
	}
	start := p.pos
	for p.pos < len(p.text) {
		switch c := p.text[p.pos]; {
		case c == '"':
			p.pos++
			return p.text[start : p.pos-1], nil
		case c < 0x20:
			return "", ErrSyntax
		case c == '\\':
			return p.escapedString(start)
		}
		p.pos++
	}
	return "", ErrSyntax
}

func (p *parser) escapedString(start int) (string, error) {
	out := []byte(p.text[start:p.pos])
	// The first half of a surrogate pair, if it was just read from an escape.
	var half rune
	for p.pos < len(p.text) {
		c := p.text[p.pos]
		p.pos++
		switch {
		case c == '"':
			return string(out), nil
		case c < 0x20:
			return "", ErrSyntax
		case c != '\\':
			out = append(out, c)
			half = 0
			continue
		}
		c = p.peek()
		p.pos++
		if i := strings.IndexByte(`"\/bfnrt`, c); i >= 0 && c != 0 {
			out = append(out, "\"\\/\b\f\n\r\t"[i])
			half = 0
			continue
		}
		if c != 'u' || len(p.text)-p.pos < 4 {
			return "", ErrSyntax
		}
		var unit rune
		for range 4 {
			digit := hexValue(p.text[p.pos])
			if digit < 0 {
				return "", ErrSyntax
			}
			unit = unit<<4 | rune(digit)
			p.pos++
		}
		switch {
		case half != 0 && 0xDC00 <= unit && unit <= 0xDFFF:
			out = utf8.AppendRune(out[:len(out)-3], 0x10000+(half-0xD800)<<10+(unit-0xDC00))
			half = 0
		case 0xD800 <= unit && unit <= 0xDFFF:
			out = encodeSurrogate(out, unit)
			half = 0
			if unit < 0xDC00 {
				half = unit
			}
		default:
			out = utf8.AppendRune(out, unit)
			half = 0
		}
	}
	return "", ErrSyntax
}

var strictBase64 = base64.RawURLEncoding.Strict()

// DecodeBase64 decodes the one form of base64url that encoding the same bytes again would give.
func DecodeBase64(value string) ([]byte, bool) {
	// The decoder would skip these.
	if strings.ContainsAny(value, "\r\n") {
		return nil, false
	}
	data, err := strictBase64.DecodeString(value)
	return data, err == nil
}

func EncodeBase64(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

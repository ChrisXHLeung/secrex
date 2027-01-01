package httpx

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/internal/js"
)

// BodyError is a body that cannot be read. Kind is set for the two kinds that the API tells apart.
type BodyError struct {
	Status int
	Kind   string
}

const (
	TooLarge    = "entity.too.large"
	ParseFailed = "entity.parse.failed"
)

func (e *BodyError) Error() string { return fmt.Sprintf("bad body: %d %s", e.Status, e.Kind) }

func (c *Ctx) hasBody() bool {
	if len(c.Request.TransferEncoding) > 0 {
		return true
	}
	length, ok := c.Get("Content-Length")
	return ok && !math.IsNaN(js.Number(length))
}

var mediaType = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9!#$&^_-]{0,126}/[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]{0,126}$`)

// IsType reports whether the request has a body of this type.
func (c *Ctx) IsType(want string) bool {
	header, _ := c.Get("Content-Type")
	value, _, _ := strings.Cut(header, ";")
	value = strings.ToLower(strings.Trim(value, " \t"))
	return c.hasBody() && value == want && mediaType.MatchString(value)
}

// ParseJSON reads a JSON body of at most this many bytes, after decompression. Other bodies are left for later parsers.
// Only an object or an array is accepted. An empty body is an empty object.
func ParseJSON(limit int64) Handler {
	return func(c *Ctx) error {
		text, ok, err := c.read("application/json", limit)
		if err != nil || !ok {
			return err
		}
		if text == "" {
			c.Body = js.Obj()
			return nil
		}
		if start := strings.TrimLeft(text, " \t\r\n"); start == "" || start[0] != '{' && start[0] != '[' {
			return &BodyError{http.StatusBadRequest, ParseFailed}
		}
		if c.Body, err = js.Parse(text); err != nil {
			return &BodyError{http.StatusBadRequest, ParseFailed}
		}
		return nil
	}
}

// Returns false if there is no body of this type, or if it was read before.
func (c *Ctx) read(contentType string, limit int64) (string, bool, error) {
	if c.consumed || !c.IsType(contentType) {
		return "", false, nil
	}
	c.consumed = true
	header, _ := c.Get("Content-Type")
	// Only UTF-8 of the many that Node.js knew.
	if charset := strings.ToLower(parameter(header, "charset")); charset != "" && charset != "utf-8" {
		return "", false, &BodyError{Status: http.StatusUnsupportedMediaType}
	}
	encoding, _ := c.Get("Content-Encoding")
	encoding = strings.ToLower(encoding)
	body := c.Request.Body
	var source io.Reader = body
	switch encoding {
	case "", "identity":
		if c.Request.ContentLength > limit {
			c.drain()
			return "", false, &BodyError{http.StatusRequestEntityTooLarge, TooLarge}
		}
	case "gzip":
		reader := &members{input: bufio.NewReader(body)}
		defer reader.Close()
		source = reader
	case "deflate":
		reader := &inflate{input: body}
		defer reader.Close()
		source = reader
	default:
		return "", false, &BodyError{Status: http.StatusUnsupportedMediaType}
	}
	var data bytes.Buffer
	size, err := io.Copy(&data, io.LimitReader(source, limit+1))
	c.drain()
	if size > limit {
		return "", false, &BodyError{http.StatusRequestEntityTooLarge, TooLarge}
	}
	if err != nil {
		return "", false, &BodyError{Status: http.StatusBadRequest}
	}
	return string(bytes.TrimPrefix(data.Bytes(), []byte("\uFEFF"))), true, nil
}

// parameter returns a parameter of a header like `value; name=value; name="value"`, or "". Of several with the same name, the
// first one counts.
func parameter(header, name string) string {
	_, rest, _ := strings.Cut(header, ";")
	for rest != "" {
		var given, value string
		given, rest, _ = strings.Cut(rest, "=")
		if at := strings.LastIndexByte(given, ';'); at >= 0 {
			given = given[at+1:]
		}
		rest = strings.TrimLeft(rest, " \t")
		if quoted, ok := strings.CutPrefix(rest, `"`); ok {
			end := 0
			var text strings.Builder
			for ; end < len(quoted) && quoted[end] != '"'; end++ {
				if quoted[end] == '\\' && end+1 < len(quoted) {
					end++
				}
				text.WriteByte(quoted[end])
			}
			if end == len(quoted) {
				return ""
			}
			value = text.String()
			_, rest, _ = strings.Cut(quoted[end+1:], ";")
		} else {
			value, rest, _ = strings.Cut(rest, ";")
			value = strings.TrimRight(value, " \t")
		}
		if strings.EqualFold(strings.Trim(given, " \t"), name) {
			return value
		}
	}
	return ""
}

// members reads gzip data, and ignores anything after it that is not gzip data.
type members struct {
	input  *bufio.Reader
	reader *gzip.Reader
	// Whether the reader is at its end and another one follows.
	ended bool
}

func (m *members) Close() {
	if m.reader != nil {
		m.reader.Close()
	}
}

func (m *members) Read(p []byte) (int, error) {
	if m.reader == nil || m.ended {
		reader, err := gzip.NewReader(m.input)
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		reader.Multistream(false)
		m.Close()
		m.reader, m.ended = reader, false
	}
	n, err := m.reader.Read(p)
	if err != io.EOF {
		return n, err
	}
	if start, _ := m.input.Peek(2); len(start) < 2 || start[0] != 0x1F || start[1] != 0x8B {
		return n, io.EOF
	}
	m.ended = true
	return n, nil
}

type inflate struct {
	input  io.Reader
	reader io.ReadCloser
}

func (i *inflate) Close() {
	if i.reader != nil {
		i.reader.Close()
	}
}

func (i *inflate) Read(p []byte) (int, error) {
	if i.reader == nil {
		reader, err := zlib.NewReader(i.input)
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
		i.reader = reader
	}
	return i.reader.Read(p)
}

package httpx

import (
	"bytes"
	"net"
	"strings"
)

// net/http refuses a path with broken percent-encoding before any handler runs, with an answer of its own. The clients of
// this server know other answers. So each broken "%" is changed to "%25" on the way in, and the path as it was sent is kept.

type connectionKey struct{}

type targets struct{ net.Listener }

func (l targets) Accept() (net.Conn, error) {
	connection, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	c := &conn{Conn: connection}
	c.start()
	return c, nil
}

type conn struct {
	net.Conn
	// Whether the first line of a request is arriving.
	inLine bool
	// Whether the current line is past the path.
	afterPath bool
	// The line as it was sent and as it was passed on, and what net/http has not read of it yet.
	sent, passed, waiting []byte
	// The start of an escape of which the rest has not arrived.
	held []byte
	err  error
}

// A longer line is refused anyway.
const maxLine = 20 << 10

// start is called when the next bytes belong to a new request. Its first byte may have been read already.
func (c *conn) start() {
	c.inLine, c.afterPath = true, false
	c.sent, c.passed = nil, nil
}

func (c *conn) Read(p []byte) (int, error) {
	if len(c.waiting) == 0 && c.err == nil {
		n, err := c.Conn.Read(p)
		if !c.inLine {
			return n, err
		}
		c.err = err
		c.waiting = c.fix(append(c.rest(), p[:n]...))
		// Only the start of an escape is there: the rest decides.
		for len(c.waiting) == 0 && c.err == nil && n > 0 && len(p) > 0 {
			n, c.err = c.Conn.Read(p)
			c.waiting = c.fix(append(c.rest(), p[:n]...))
		}
		if c.err != nil {
			c.waiting = append(c.waiting, c.rest()...)
		}
	}
	n := copy(p, c.waiting)
	c.waiting = c.waiting[n:]
	if len(c.waiting) > 0 || c.err == nil {
		return n, nil
	}
	err := c.err
	c.err = nil
	return n, err
}

// rest returns and removes what fix() held back.
func (c *conn) rest() []byte {
	held := c.held
	c.held = nil
	return held
}

func (c *conn) fix(data []byte) []byte {
	out := make([]byte, 0, len(data)+8)
	for i := 0; i < len(data); i++ {
		char := data[i]
		// A body never starts like this. It can only be here if a client sent the next request without waiting.
		if len(c.sent) == 0 && char != ' ' && !('A' <= char && char <= 'Z') && char != '\r' && char != '\n' {
			c.inLine = false
		}
		if !c.inLine || len(c.sent) > maxLine {
			c.inLine = false
			return append(out, data[i:]...)
		}
		passed := data[i : i+1]
		switch {
		case char == '\n' && len(bytes.TrimSpace(c.sent)) == 0:
			// Empty lines before a request are allowed.
		case char == '\n':
			c.inLine = false
		case char == '?':
			c.afterPath = true
		case char == '%' && !c.afterPath:
			if i+2 >= len(data) && !decided(data[i+1:]) {
				c.held = append([]byte(nil), data[i:]...)
				return out
			}
			if i+2 >= len(data) || !isHex(data[i+1]) || !isHex(data[i+2]) {
				passed = []byte("%25")
			}
		}
		c.sent = append(c.sent, char)
		c.passed = append(c.passed, passed...)
		out = append(out, passed...)
	}
	return out
}

// decided reports whether the bytes after "%" already show that it is broken.
func decided(data []byte) bool { return len(data) > 0 && !isHex(data[0]) }

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// original returns the target of the request as it was sent.
func (c *conn) original(target string) string {
	if len(c.sent) == len(c.passed) || !strings.Contains(string(c.passed), " "+target+" ") {
		return target
	}
	fields := strings.Fields(string(c.sent))
	if len(fields) < 2 {
		return target
	}
	return fields[len(fields)-2]
}

// CloseWrite lets net/http end a connection without losing the answer.
func (c *conn) CloseWrite() error {
	if half, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return half.CloseWrite()
	}
	return nil
}

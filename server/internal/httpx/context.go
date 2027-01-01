package httpx

import (
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/internal/js"
)

// Ctx is one request and its answer. The answer is kept until all handlers have returned.
type Ctx struct {
	Request *http.Request
	// Path is the path as it was sent, without the prefix of the router that runs.
	Path string
	// Header is the header of the answer.
	Header http.Header
	// Body is what ParseJSON read.
	Body any
	// Locals is for the handlers of one router.
	Locals any

	params   map[string]string
	hops     int
	consumed bool
	input    *input
	control  *http.ResponseController
	// Whether the client still sends something that will not be read.
	unread bool
	done   bool
	status int
	body   []byte
}

// Param returns a parameter of the route.
func (c *Ctx) Param(name string) string { return c.params[name] }

// Headers of which Node.js keeps only the first. It joins the others.
var single = map[string]bool{
	"Age": true, "Authorization": true, "Content-Length": true, "Content-Type": true, "Etag": true, "Expires": true,
	"From": true, "Host": true, "If-Modified-Since": true, "If-Unmodified-Since": true, "Last-Modified": true,
	"Location": true, "Max-Forwards": true, "Proxy-Authorization": true, "Referer": true, "Retry-After": true,
	"Server": true, "User-Agent": true,
}

// Get returns a header of the request, and whether it was sent. The name must have its canonical form.
func (c *Ctx) Get(name string) (string, bool) {
	values := c.Request.Header[name]
	switch {
	case len(values) == 0:
		return "", false
	case single[name]:
		return values[0], true
	}
	return strings.Join(values, ", "), true
}

// IP is the address of the client, as the proxies that are trusted report it. Anyone can send the header, so only as many
// of its addresses count as there are proxies, from the end.
func (c *Ctx) IP() string {
	host, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		host = c.Request.RemoteAddr
	}
	header, _ := c.Get("X-Forwarded-For")
	parts := strings.Split(header, ",")
	for i, hops := len(parts)-1, c.hops; i >= 0 && hops > 0; i-- {
		if part := strings.Trim(parts[i], " "); part != "" {
			host = part
			hops--
		}
	}
	return host
}

func (c *Ctx) finish(status int, body []byte) {
	c.done = true
	c.status = status
	c.body = body
	if status == http.StatusNoContent {
		c.Header.Del("Content-Type")
		c.Header.Del("Content-Length")
		c.body = nil
		return
	}
	c.Header.Set("Content-Length", strconv.Itoa(len(body)))
}

// Send answers with a text of this type.
func (c *Ctx) Send(status int, contentType string, body []byte) error {
	c.Header.Set("Content-Type", contentType)
	c.finish(status, body)
	return nil
}

func (c *Ctx) JSON(status int, value any) error {
	return c.Send(status, "application/json; charset=utf-8", js.Stringify(value))
}

// Status answers with the name of the status.
func (c *Ctx) Status(status int) error {
	return c.Send(status, "text/plain; charset=utf-8", []byte(http.StatusText(status)))
}

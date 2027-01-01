package httpx

import (
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

// A client that is still sending may not read the answer. So the rest of a request that is not needed is read as well, but
// only this much and for this long. Every request that a client may send fits. After more than that, the connection ends.
const (
	maxDiscarded = 8 << 20
	discardTime  = 5 * time.Second
)

// input is the body of a request, and knows how much of it has been read.
type input struct {
	io.ReadCloser
	count int64
	ended bool
	// Whether reading failed: the client is gone, or its time is up.
	broken bool
	// Whether the time for sending the request was up while the body was still needed.
	late bool
	// Whether the rest is only read to get rid of it.
	discarding bool
}

func (i *input) Read(p []byte) (int, error) {
	n, err := i.ReadCloser.Read(p)
	i.count += int64(n)
	i.ended = i.ended || err == io.EOF
	i.broken = i.broken || err != nil && err != io.EOF
	i.late = i.late || !i.discarding && errors.Is(err, os.ErrDeadlineExceeded)
	return n, err
}

// tooLong reports whether it is already known that the rest of the body will not be read.
func (c *Ctx) tooLong() bool { return c.unread || c.Request.ContentLength-c.input.count > maxDiscarded }

// drain reads the rest of the body. If that is too much or takes too long, unread is set.
func (c *Ctx) drain() {
	if c.input.ended || c.unread {
		return
	}
	if c.input.broken || c.tooLong() {
		c.unread = true
		return
	}
	c.input.discarding = true
	c.control.SetReadDeadline(time.Now().Add(discardTime))
	io.CopyN(io.Discard, c.input, maxDiscarded+1)
	if c.unread = !c.input.ended; !c.unread {
		c.control.SetReadDeadline(time.Time{})
	}
}

// hangUp ends the connection after the answer. What the client still sends is read for a moment, because closing at once could
// make the client lose the answer. It never counts as another request.
func (c *Ctx) hangUp() {
	connection, _, err := c.control.Hijack()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(discardTime))
	if half, ok := connection.(interface{ CloseWrite() error }); ok {
		half.CloseWrite()
	}
	io.CopyN(io.Discard, connection, maxDiscarded)
}

// refuseLate gives the answer of Node.js for a request that was not complete in time. It has none of the other headers, and the
// connection ends.
func refuseLate(control *http.ResponseController) {
	connection, _, err := control.Hijack()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(discardTime))
	io.WriteString(connection, "HTTP/1.1 408 Request Timeout\r\nConnection: close\r\n\r\n")
}

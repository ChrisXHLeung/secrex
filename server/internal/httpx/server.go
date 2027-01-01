package httpx

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

// Options of a server.
type Options struct {
	// Hops is the number of proxies in front of the server.
	Hops int
	// RequestTimeout is the time a client has for sending a request.
	RequestTimeout time.Duration
}

// Server is an HTTP server with a router.
type Server struct {
	http   *http.Server
	router *Router
	hops   int
}

// NewServer makes a server. The router has to answer every request, also after an error.
func NewServer(router *Router, options Options) *Server {
	s := &Server{router: router, hops: options.Hops}
	s.http = &http.Server{
		Handler:                      s,
		ReadHeaderTimeout:            10 * time.Second,
		ReadTimeout:                  options.RequestTimeout,
		IdleTimeout:                  5 * time.Second,
		MaxHeaderBytes:               16 << 10,
		DisableGeneralOptionsHandler: true,
		// Its messages can contain addresses.
		ErrorLog: log.New(io.Discard, "", 0),
		ConnContext: func(ctx context.Context, connection net.Conn) context.Context {
			return context.WithValue(ctx, connectionKey{}, connection)
		},
		ConnState: func(connection net.Conn, state http.ConnState) {
			if state == http.StateIdle {
				connection.(*conn).start()
			}
		},
	}
	return s
}

// Serve runs until Shutdown.
func (s *Server) Serve(listener net.Listener) error {
	if err := s.http.Serve(targets{listener}); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown returns once the last request has been answered.
func (s *Server) Shutdown(ctx context.Context) error { return s.http.Shutdown(ctx) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	control := http.NewResponseController(w)
	// Otherwise net/http would close the connection of a client that is still sending a large body.
	control.EnableFullDuplex()
	if expect := r.Header.Get("Expect"); strings.EqualFold(expect, "100-continue") {
		w.WriteHeader(http.StatusContinue)
	}
	target := r.RequestURI
	if connection, ok := r.Context().Value(connectionKey{}).(*conn); ok {
		target = connection.original(target)
	}
	body := &input{ReadCloser: r.Body, ended: r.Body == http.NoBody}
	r.Body = body
	c := &Ctx{Request: r, Header: w.Header(), hops: s.hops, input: body, control: control}
	c.Path, _, _ = strings.Cut(relative(target), "?")
	err := s.router.run(c)
	if body.late {
		refuseLate(control)
		return
	}
	if err != nil || !c.done {
		// Only if the error handler itself failed.
		c.finish(http.StatusInternalServerError, nil)
	}
	if c.tooLong() {
		c.Header.Set("Connection", "close")
	}
	w.WriteHeader(c.status)
	if r.Method != http.MethodHead {
		w.Write(c.body)
	}
	control.Flush()
	if c.drain(); c.unread {
		c.hangUp()
	}
}

// relative removes the scheme and the host that a proxy may put in front of the path.
func relative(target string) string {
	if strings.HasPrefix(target, "/") {
		return target
	}
	if _, rest, ok := strings.Cut(target, "://"); ok {
		if start := strings.IndexByte(rest, '/'); start >= 0 {
			return rest[start:]
		}
	}
	return "/"
}

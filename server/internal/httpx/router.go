// Package httpx answers requests by the rules of the Express version that the Node.js server used. net/http alone would
// redirect some paths, answer 405 for others, and write other bodies.
package httpx

import (
	"reflect"
	"slices"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/internal/js"
)

// Handler answers a request. If it does neither that nor return an error, the next one that matches runs.
type Handler func(c *Ctx) error

// Router runs its layers in the order in which they were added.
type Router struct {
	// OnError gets the errors of the layers. It answers, or returns an error for the router around this one.
	OnError func(c *Ctx, err error) error
	layers  []layer
	params  map[string]Handler
}

type layer struct {
	// A route has a path and a method. Anything else has a prefix.
	path     []string
	method   string
	prefix   string
	handlers []Handler
	mounted  *Router
}

// Use adds handlers for every path at or below the prefix. "" means every path.
func (r *Router) Use(prefix string, handlers ...Handler) {
	r.layers = append(r.layers, layer{prefix: prefix, handlers: handlers})
}

// Mount adds a router that sees paths without the prefix.
func (r *Router) Mount(prefix string, router *Router) {
	r.layers = append(r.layers, layer{prefix: prefix, mounted: router})
}

// Handle adds a route. In the path, a part that starts with ":" is a parameter.
func (r *Router) Handle(name, path string, handlers ...Handler) {
	r.layers = append(r.layers, layer{path: strings.Split(path[1:], "/"), method: name, handlers: handlers})
}

func (r *Router) Get(path string, handlers ...Handler)  { r.Handle("GET", path, handlers...) }
func (r *Router) Post(path string, handlers ...Handler) { r.Handle("POST", path, handlers...) }

// Param adds a check of the parameter with this name. It runs before the handlers of every route that has the parameter.
func (r *Router) Param(name string, check Handler) {
	if r.params == nil {
		r.params = map[string]Handler{}
	}
	r.params[name] = check
}

// BadEncoding is the error for a parameter with broken percent-encoding.
type BadEncoding struct{}

func (BadEncoding) Error() string { return "broken percent-encoding" }

func (r *Router) run(c *Ctx) error {
	var allowed []string
	err := r.runLayers(c, &allowed)
	// A request that was not complete in time gets its answer from the server.
	if err != nil && !c.done && !c.input.late && r.OnError != nil {
		err = safely(func(c *Ctx) error { return r.OnError(c, err) }, c)
	}
	if err == nil && !c.done && len(allowed) > 0 {
		slices.Sort(allowed)
		c.Header.Set("Allow", strings.Join(slices.Compact(allowed), ", "))
		c.Header.Set("X-Content-Type-Options", "nosniff")
		c.Header.Set("Content-Type", "text/plain")
		c.finish(200, []byte(c.Header.Get("Allow")))
	}
	return err
}

func (r *Router) runLayers(c *Ctx, allowed *[]string) error {
	name := c.Request.Method
	path := c.Path
	for _, layer := range r.layers {
		if layer.path == nil {
			rest, ok := cut(path, layer.prefix)
			if !ok {
				continue
			}
			c.Path = rest
			var err error
			if layer.mounted != nil {
				err = layer.mounted.run(c)
			} else {
				err = c.runAll(layer.handlers)
			}
			c.Path = path
			if err != nil || c.done {
				return err
			}
			continue
		}
		params, ok, err := match(layer.path, path)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		c.params = params
		// Express also checks the parameters for HEAD if the route has no handler for it, but not for other methods.
		if name == "HEAD" || layer.handles(name) {
			if err := r.checkParams(c, layer.path); err != nil || c.done {
				return err
			}
		}
		if layer.handles(name) {
			if err := c.runAll(layer.handlers); err != nil || c.done {
				return err
			}
		} else if name == "OPTIONS" {
			*allowed = append(*allowed, layer.method)
			if layer.method == "GET" {
				*allowed = append(*allowed, "HEAD")
			}
		}
	}
	return nil
}

func (l layer) handles(name string) bool {
	return l.method == name || l.method == "GET" && name == "HEAD"
}

func (r *Router) checkParams(c *Ctx, path []string) error {
	for _, part := range path {
		name, ok := strings.CutPrefix(part, ":")
		if !ok || r.params[name] == nil {
			continue
		}
		if err := safely(r.params[name], c); err != nil || c.done {
			return err
		}
	}
	return nil
}

func (c *Ctx) runAll(handlers []Handler) error {
	for _, handler := range handlers {
		if err := safely(handler, c); err != nil || c.done {
			return err
		}
	}
	return nil
}

// Panic is the error for a handler that panicked. What it panicked with may hold anything, so only its type is kept.
type Panic struct{ Type string }

func (p Panic) Error() string { return "panic: " + p.Type }

func safely(handler Handler, c *Ctx) (err error) {
	defer func() {
		if problem := recover(); problem != nil {
			err = Panic{reflect.TypeOf(problem).String()}
		}
	}()
	return handler(c)
}

// cut removes a prefix, whatever its case. What is left starts with a slash.
func cut(path, prefix string) (string, bool) {
	if len(path) < len(prefix) || !equalASCII(path[:len(prefix)], prefix) {
		return "", false
	}
	rest := path[len(prefix):]
	if rest == "" {
		return "/", true
	}
	return rest, rest[0] == '/'
}

func match(parts []string, path string) (map[string]string, bool, error) {
	var params map[string]string
	for _, part := range parts {
		if path == "" || path[0] != '/' {
			return nil, false, nil
		}
		path = path[1:]
		end := strings.IndexByte(path, '/')
		if end < 0 {
			end = len(path)
		}
		given := path[:end]
		path = path[end:]
		switch {
		case strings.HasPrefix(part, ":"):
			if given == "" {
				return nil, false, nil
			}
			if params == nil {
				params = map[string]string{}
			}
			params[part[1:]] = given
		case given != part && !equalASCII(given, part):
			return nil, false, nil
		}
	}
	if path != "" && path != "/" {
		return nil, false, nil
	}
	// Only now, because a path that does not match may contain anything.
	for name, value := range params {
		decoded, ok := js.DecodeURIComponent(value)
		if !ok {
			return nil, false, BadEncoding{}
		}
		params[name] = decoded
	}
	return params, true, nil
}

// Only ASCII letters have two cases here.
func equalASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

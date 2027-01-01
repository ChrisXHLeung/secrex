// Package app puts together what the server answers.
package app

import (
	"log"
	"net/http"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/assets"
	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/httpx"
	"github.com/ChrisXHLeung/secrex/server/internal/js"
	"github.com/ChrisXHLeung/secrex/server/internal/secret"
)

// Options of the server.
type Options struct {
	// Origin is the public address of the server, without a slash at the end.
	Origin             string
	Instance, Revision string
	Ready              func() bool
	Store              *secret.Store
	Limits             secret.Limits
}

const (
	secretBody = 8_000_000
	smallBody  = 24 << 10
)

// New returns the router. The order matters: it decides which of several problems a request is refused for.
func New(options Options) *httpx.Router {
	router := &httpx.Router{OnError: answerError}
	router.Use("", setHeaders(strings.HasPrefix(options.Origin, "https:")))
	router.Use("/api", checkOrigin(options.Origin))
	router.Post("/api/secrex", httpx.ParseJSON(secretBody))
	router.Use("", httpx.ParseJSON(smallBody))

	router.Get("/healthz", func(c *httpx.Ctx) error {
		return c.JSON(http.StatusOK, js.Obj("status", "ok", "version", "1.0.0"))
	})
	router.Get("/readyz", func(c *httpx.Ctx) error {
		if !options.Ready() {
			return c.JSON(http.StatusServiceUnavailable, js.Obj("status", "unavailable"))
		}
		return c.JSON(http.StatusOK, js.Obj("status", "ok", "instance", options.Instance, "revision", options.Revision))
	})
	router.Get("/cli/install.sh", func(c *httpx.Ctx) error {
		return c.Send(http.StatusOK, "text/plain; charset=utf-8", assets.InstallScript)
	})
	router.Mount("/api/secrex", secret.API(options.Store, options.Limits))
	router.Use("", func(*httpx.Ctx) error { return apperr.New(http.StatusNotFound, "Endpoint not found.") })
	return router
}

func setHeaders(secure bool) httpx.Handler {
	return func(c *httpx.Ctx) error {
		c.Header.Set("Cache-Control", "no-store, max-age=0")
		c.Header.Set("X-Content-Type-Options", "nosniff")
		c.Header.Set("Referrer-Policy", "no-referrer")
		c.Header.Set("X-Frame-Options", "DENY")
		c.Header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if secure {
			c.Header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		return nil
	}
}

func checkOrigin(origin string) httpx.Handler {
	return func(c *httpx.Ctx) error {
		if c.Request.Method != http.MethodPost {
			return nil
		}
		if sent, _ := c.Get("Origin"); sent != origin || !c.IsType("application/json") {
			return apperr.New(http.StatusForbidden, "Invalid request origin.")
		}
		return nil
	}
}

func answerError(c *httpx.Ctx, err error) error {
	status, message := http.StatusInternalServerError, "The service is temporarily unavailable. Please try again."
	switch problem := err.(type) {
	case *apperr.Error:
		status, message = problem.Status, problem.Message
	case *httpx.BodyError:
		switch problem.Kind {
		case httpx.TooLarge:
			status, message = http.StatusRequestEntityTooLarge, "The submitted content is too large."
		case httpx.ParseFailed:
			status, message = http.StatusBadRequest, "Invalid request format."
		}
	}
	// Never log request bodies, headers, credentials, tokens, or encryption keys.
	if status == http.StatusInternalServerError {
		log.Println("Request failed:", apperr.Code(err))
	}
	return c.JSON(status, js.Obj("error", message))
}

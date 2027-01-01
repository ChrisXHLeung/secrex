// Package config reads the settings of the server.
package config

import (
	"errors"
	"math"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ChrisXHLeung/secrex/server/internal/js"
	"github.com/ChrisXHLeung/secrex/server/internal/secret"
)

// The largest whole number that JavaScript can count to.
const maxInteger = 1<<53 - 1

// Settings are all settings except for the key of the database.
type Settings struct {
	Host string
	Port int64
	// Origin is the public address of the server, without a slash at the end.
	Origin string
	// ProxyHops is the number of proxies in front of the server.
	ProxyHops int
	// Database is the path of the database.
	Database string
	Store    secret.Options
	Limits   secret.Limits
	// Cleanup is how often what has expired is deleted, in milliseconds.
	Cleanup            int64
	Instance, Revision string
}

// Read never repeats a value in an error.
func Read(env *Env) (*Settings, error) {
	s := &Settings{Instance: env.text("INSTANCE_ID", "single"), Revision: env.text("APP_REVISION", "v1")}
	var err error
	if s.Host, s.Port, err = Address(env); err != nil {
		return nil, err
	}
	local := s.Host
	if s.Host == "0.0.0.0" {
		local = "127.0.0.1"
	}
	s.Origin = env.text("PUBLIC_ORIGIN", "http://"+net.JoinHostPort(local, strconv.FormatInt(s.Port, 10)))
	// The name is from the Node.js server, because deployments set it.
	if env.text("NODE_ENV", "") == "production" && !strings.HasPrefix(s.Origin, "https://") {
		return nil, errors.New("Production requires an HTTPS PUBLIC_ORIGIN")
	}
	if !isOrigin(s.Origin) {
		return nil, errors.New("PUBLIC_ORIGIN must be an origin without a trailing slash")
	}
	hops, err := env.number("TRUST_PROXY_HOPS", 0, 0, 10)
	if err != nil {
		return nil, err
	}
	s.ProxyHops = int(hops)
	if err := s.readPaths(env); err != nil {
		return nil, err
	}
	for _, number := range []struct {
		name          string
		place         *int64
		fallback, max int64
	}{
		{"MAX_PENDING_TTL_MS", &s.Store.Pending, 604800000, maxInteger},
		{"SESSION_TTL_MS", &s.Store.Session, 300000, maxInteger},
		{"MAX_RECORDS", &s.Store.MaxRecords, 2000, maxInteger},
		{"MAX_TOTAL_BYTES", &s.Store.MaxTotalBytes, 256 << 20, maxInteger},
		{"MAX_ATTACHMENT_TOTAL_BYTES", &s.Store.MaxAttachmentBytes, 512 << 20, maxInteger},
		{"MAX_WAITS", &s.Store.MaxWaits, 5000, maxInteger},
		{"CREATE_LIMIT_PER_MINUTE", &s.Limits.Create, 20, maxInteger},
		{"WAIT_CREATE_LIMIT_PER_MINUTE", &s.Limits.WaitCreate, 10, maxInteger},
		{"WAIT_LOOKUP_LIMIT_PER_MINUTE", &s.Limits.WaitLookup, 60, maxInteger},
		{"WAIT_POLL_LIMIT_PER_MINUTE", &s.Limits.WaitPoll, 1200, maxInteger},
		// The longest interval that a timer of Node.js could have.
		{"CLEANUP_INTERVAL_MS", &s.Cleanup, 30000, math.MaxInt32},
	} {
		if *number.place, err = env.number(number.name, number.fallback, 1, number.max); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Address returns where the server listens.
func Address(env *Env) (host string, port int64, err error) {
	if port, err = env.number("PORT", 9999, 1, 65535); err != nil {
		return "", 0, err
	}
	host = env.text("HOST", "127.0.0.1")
	if !slices.Contains([]string{"127.0.0.1", "0.0.0.0", "::1"}, host) {
		return "", 0, errors.New("HOST must be 127.0.0.1, 0.0.0.0, or ::1")
	}
	return host, port, nil
}

// DB_PATH is only for the database. Without DATA_DIR, the attachments are next to it.
func (s *Settings) readPaths(env *Env) error {
	directory := env.text("DATA_DIR", "")
	s.Database = env.text("DB_PATH", "")
	if s.Database == "" {
		s.Database = filepath.Join(env.text("DATA_DIR", "./data"), "secrex.sqlite")
	}
	if directory == "" {
		directory = filepath.Dir(s.Database)
	}
	var err error
	if s.Database, err = filepath.Abs(s.Database); err == nil {
		s.Store.AttachmentDir, err = filepath.Abs(filepath.Join(directory, "attachments"))
	}
	if err != nil {
		return errors.New("Cannot find the working directory")
	}
	return nil
}

func isOrigin(value string) bool {
	address, err := url.Parse(value)
	return err == nil && (address.Scheme == "http" || address.Scheme == "https") && address.Hostname() != "" &&
		value == address.Scheme+"://"+address.Host && value == strings.ToLower(value) &&
		!(address.Scheme == "http" && address.Port() == "80") && !(address.Scheme == "https" && address.Port() == "443")
}

func (e *Env) text(name, fallback string) string {
	if value, ok := e.Lookup(name); ok {
		return value
	}
	return fallback
}

func (e *Env) number(name string, fallback, min, max int64) (int64, error) {
	text, ok := e.Lookup(name)
	if !ok {
		return fallback, nil
	}
	value, ok := js.SafeInteger(js.Number(text))
	if !ok || value < min || value > max {
		return 0, errors.New("Invalid " + name)
	}
	return value, nil
}

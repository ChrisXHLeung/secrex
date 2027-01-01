// Command secrex-server is the server. "secrex-server --help" shows how to use it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ChrisXHLeung/secrex/server/internal/app"
	"github.com/ChrisXHLeung/secrex/server/internal/apperr"
	"github.com/ChrisXHLeung/secrex/server/internal/argon"
	"github.com/ChrisXHLeung/secrex/server/internal/config"
	"github.com/ChrisXHLeung/secrex/server/internal/database"
	"github.com/ChrisXHLeung/secrex/server/internal/httpx"
	"github.com/ChrisXHLeung/secrex/server/internal/licenses"
	"github.com/ChrisXHLeung/secrex/server/internal/schema"
	"github.com/ChrisXHLeung/secrex/server/internal/secret"
)

// Releases set it with -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage:
  secrex-server [--env-file FILE]              Run the server
  secrex-server healthcheck [--env-file FILE]  Exit with 0 if the server on this computer is ready
  secrex-server --version                      Show the version
  secrex-server --licenses                     Show the licenses of everything in this program

FILE has one setting per line, such as PUBLIC_ORIGIN=https://secrex.example.com.
An environment variable comes before the same setting in FILE.
Settings: https://github.com/ChrisXHLeung/secrex/blob/main/docs/SELF_HOSTING.md
`

// Go collects garbage more often when its memory gets close to this. Four hashes at once, the most there can be, take 256 MiB.
// It fits a container with 512 MiB, and GOMEMLIMIT can set another value.
const memoryLimit = 448 << 20

func main() {
	log.SetFlags(0)
	syscall.Umask(0o077)
	args := os.Args[1:]
	check := len(args) > 0 && args[0] == "healthcheck"
	if check {
		args = args[1:]
	}
	flags := flag.NewFlagSet("secrex-server", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file := flags.String("env-file", "", "")
	showVersion := flags.Bool("version", false, "")
	showLicenses := flags.Bool("licenses", false, "")
	err := flags.Parse(args)
	if err == nil && flags.NArg() > 0 {
		err = errors.New("unknown argument: " + flags.Arg(0))
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Print(usage)
		return
	case err != nil:
		fmt.Fprintf(os.Stderr, "%v\n\n%s", err, usage)
		os.Exit(2)
	case *showVersion:
		fmt.Println("secrex-server", version)
		return
	case *showLicenses:
		err = licenses.Write(os.Stdout)
	default:
		var env *config.Env
		if env, err = config.LoadEnv(*file); err != nil {
			break
		}
		if check {
			err = healthcheck(env)
		} else {
			err = run(env)
		}
	}
	if err != nil {
		log.Println(err)
		os.Exit(1)
	}
}

func healthcheck(env *config.Env) error {
	host, port, err := config.Address(env)
	if err != nil {
		return err
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	// Without the proxies of the environment.
	client := http.Client{Transport: &http.Transport{}, Timeout: 4 * time.Second}
	response, err := client.Get("http://" + net.JoinHostPort(host, strconv.FormatInt(port, 10)) + "/readyz")
	if err != nil {
		return errors.New("not reachable")
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return errors.New("not ready")
	}
	return nil
}

func listen(host string, port int64) (net.Listener, error) {
	network := "tcp4"
	if strings.Contains(host, ":") {
		network = "tcp6"
	}
	listener, err := net.Listen(network, net.JoinHostPort(host, strconv.FormatInt(port, 10)))
	if err != nil {
		return nil, fmt.Errorf("Cannot listen on %s:%d: %w", host, port, errors.Unwrap(err))
	}
	return listener, nil
}

func run(env *config.Env) error {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(memoryLimit)
	}
	settings, err := config.Read(env)
	if err != nil {
		return err
	}
	key, err := database.ParseKey(env.Take("DB_ENCRYPTION_KEY"))
	if err != nil {
		return err
	}
	// Before anything touches the attachments.
	db, err := database.Open(settings.Database, key, schema.SQL)
	if err != nil {
		return err
	}
	settings.Store.Clock = secret.Now
	store, err := secret.Open(db, settings.Store)
	if err != nil {
		return err
	}

	var draining atomic.Bool
	server := httpx.NewServer(app.New(app.Options{
		Origin:   settings.Origin,
		Instance: settings.Instance,
		Revision: settings.Revision,
		Ready:    func() bool { return !draining.Load() },
		Store:    store,
		Limits:   settings.Limits,
	}), httpx.Options{Hops: settings.ProxyHops, RequestTimeout: time.Minute})
	listener, err := listen(settings.Host, settings.Port)
	if err != nil {
		return err
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	fmt.Printf("Secrex server listening on %s:%d\n", settings.Host, settings.Port)
	stopCleanup := every(time.Duration(settings.Cleanup)*time.Millisecond, func() {
		if err := store.Sweep(); err != nil {
			log.Println("Retention cleanup failed:", apperr.Code(err))
		}
	})

	select {
	case err := <-failed:
		return err
	case <-signals:
	}
	draining.Store(true)
	time.AfterFunc(10*time.Second, func() { os.Exit(1) })
	// Nothing may use the database any more when it is closed.
	var group sync.WaitGroup
	group.Go(stopCleanup)
	group.Go(func() { server.Shutdown(context.Background()) })
	group.Wait()
	argon.Stop()
	return db.Close()
}

// Runs a task at every interval. The function that it returns ends that, and waits for the task if it is running.
func every(interval time.Duration, task func()) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var running sync.WaitGroup
	running.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				task()
			}
		}
	})
	return func() {
		cancel()
		running.Wait()
	}
}

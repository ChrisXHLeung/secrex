package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"

	"github.com/ChrisXHLeung/secrex/cli/internal/releaseverify"
	"github.com/ChrisXHLeung/secrex/cli/internal/selfupdate"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

const (
	updateFlag      = "--update"
	maxReleaseBytes = 32 * 1024 * 1024
	nothingChanged  = "; nothing was changed"
	installHint     = "\nCommand that installs the latest version: " + updateCommand
)

// releaseArchives are the ends of the names of the archives in a release, by operating system and architecture.
var releaseArchives = map[string]string{
	"linux/amd64":   "linux_amd64.tar.gz",
	"darwin/arm64":  "darwin_arm64.tar.gz",
	"windows/amd64": "windows_amd64.zip",
}

func updateError(code int, message string, err error) error {
	return &Error{Code: code, Message: message + installHint, Err: err}
}

// runUpdate replaces this program and secrex-verify with the latest release. The release is trusted only because of its
// signature for the public key in this program. It reads no credential and no configuration, and starts no other program.
// No flag and no environment variable changes the addresses or the public key.
func (a *App) runUpdate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	if err := parseFlags(fs, args, "update"); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.printUpdateHelp(a.stdout())
			return nil
		}
		return err
	}
	installed := releaseverify.ParseSequence(releaseSeq)
	if !releaseverify.IsReleaseTag(version) || installed == 0 {
		return updateError(ExitUsage, "this program (version "+version+") is not a release that can update itself"+nothingChanged, nil)
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	archive, ok := releaseArchives[platform]
	if !ok {
		return updateError(ExitUsage, "releases have no program for "+platform+nothingChanged, nil)
	}
	programs, err := selfupdate.Find()
	if err != nil {
		return updateError(ExitFile, err.Error()+nothingChanged, err)
	}
	programs.RemoveOld()

	// From here on, a signal can only cancel ctx, so that the new folder is always deleted. The same goes for a closed pipe.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	ctx, stop := catchTermination(ctx)
	defer stop()

	latest, err := transport.LatestReleaseTag(ctx)
	if err != nil {
		return stoppedUpdate(ctx, err)
	}
	if latest == version {
		return a.updateResult("secrex "+version+" is already the latest release\n", "this is already the latest release")
	}
	folder, err := programs.NewFolder()
	if err != nil {
		return updateError(ExitFile, "cannot write to the folder of the running program: "+err.Error()+nothingChanged, err)
	}
	defer func() { _ = os.RemoveAll(folder) }()

	update := releaseDownload{a: a, folder: folder, tag: latest}
	remote, err := update.info(ctx)
	if errors.Is(err, errNoSequence) && ctx.Err() == nil {
		return newerInstalled(latest + " (it has no sequence number)")
	}
	if err != nil {
		return stoppedUpdate(ctx, err)
	}
	switch {
	case remote.Sequence < installed:
		return newerInstalled(latest)
	case remote.Sequence == installed:
		return updateError(ExitCrypto, "the latest release "+latest+" has the same sequence number as the installed version "+version+nothingChanged, nil)
	}
	archive = "secrex_" + latest + "_" + archive
	if err := update.verified(ctx, archive, maxReleaseBytes); err != nil {
		return stoppedUpdate(ctx, err)
	}
	if err := programs.Unpack(filepath.Join(folder, archive), folder); err != nil {
		return stoppedUpdate(ctx, err)
	}
	if ctx.Err() != nil {
		return stoppedUpdate(ctx, ctx.Err())
	}

	// Signals have no effect anymore.
	if err := programs.Replace(folder); err != nil {
		message := "cannot replace the programs: " + err.Error()
		var failed *selfupdate.ReplaceError
		if errors.As(err, &failed) && failed.VerifyReplaced {
			message += "; secrex-verify is now version " + latest + ", but secrex is still version " + version
		} else {
			message += "; secrex is still version " + version
		}
		return updateError(ExitFile, message, err)
	}
	return a.updateResult("Updated "+programs.Path()+"\nOld version: "+version+"\nNew version: "+latest+"\n", "the update is complete")
}

func (a *App) updateResult(text, done string) error {
	if _, err := io.WriteString(a.stdout(), text); err != nil {
		return &Error{Code: ExitFile, Message: done + ", but the result could not be written", Err: err}
	}
	return nil
}

// newerInstalled is the error for a verified release that is older than this program. It does not show the install command,
// which would replace the installed version with the older one.
func newerInstalled(latest string) error {
	return &Error{Code: ExitCrypto, Message: "installed version " + version + " is newer than the current latest release " + latest + nothingChanged}
}

// stoppedUpdate explains an error before anything was replaced.
func stoppedUpdate(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return &Error{Code: ExitInterrupted, Message: "interrupted" + nothingChanged, Err: ctx.Err()}
	}
	code := ExitFile
	var network *transport.Error
	switch {
	case errors.As(err, &network):
		code = ExitNetwork
	case errors.Is(err, releaseverify.ErrInvalid), errors.Is(err, releaseverify.ErrPublicKey), errors.Is(err, selfupdate.ErrArchive):
		code = ExitCrypto
	}
	return updateError(code, err.Error()+nothingChanged, err)
}

// releaseDownload saves files of the release with this tag in the folder.
type releaseDownload struct {
	a      *App
	folder string
	tag    string
}

// errNoSequence indicates a verified release from before sequence numbers. It is older than any program that can update
// itself.
var errNoSequence = errors.New("the release has no sequence number")

// info downloads the signed list of the files and what the release says about itself. Only a list with a valid signature
// and names that all belong to the tag can lead to errNoSequence. If the list has InfoFile, a release without it is invalid.
func (d releaseDownload) info(ctx context.Context) (releaseverify.Info, error) {
	if err := d.save(ctx, releaseverify.SumsFile, releaseverify.MaxSumsBytes); err != nil {
		return releaseverify.Info{}, err
	}
	if err := d.save(ctx, releaseverify.SignatureFile, releaseverify.SignatureBytes); err != nil {
		return releaseverify.Info{}, err
	}
	listed, err := releaseverify.ListedFiles(releaseverify.PublicKeyPEM(), d.folder, d.tag)
	if err != nil {
		return releaseverify.Info{}, err
	}
	name := releaseverify.InfoFile(d.tag)
	if !slices.Contains(listed, name) {
		return releaseverify.Info{}, errNoSequence
	}
	err = d.verified(ctx, name, releaseverify.MaxInfoBytes)
	var network *transport.Error
	if errors.As(err, &network) && network.StatusCode == http.StatusNotFound {
		return releaseverify.Info{}, fmt.Errorf("%w: the release %s has no file %s", releaseverify.ErrInvalid, d.tag, name)
	}
	if err != nil {
		return releaseverify.Info{}, err
	}
	data, err := os.ReadFile(filepath.Join(d.folder, name))
	if err != nil {
		return releaseverify.Info{}, err
	}
	return releaseverify.ParseInfo(data, d.tag)
}

// verified downloads a file and checks it against the signed list.
func (d releaseDownload) verified(ctx context.Context, name string, limit int64) error {
	if err := d.save(ctx, name, limit); err != nil {
		return err
	}
	_, err := releaseverify.VerifyFiles(releaseverify.PublicKeyPEM(), d.folder, d.tag, []string{name})
	return err
}

func (d releaseDownload) save(ctx context.Context, name string, limit int64) (err error) {
	fmt.Fprintf(d.a.stderr(), "Downloading %s\n", name)
	f, err := os.OpenFile(filepath.Join(d.folder, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	return transport.DownloadReleaseFile(ctx, d.tag, name, f, limit)
}

func (a *App) printUpdateHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  secrex --update
  secrex update

Replaces this program, and secrex-verify in the same folder, with the latest
release. Only works for a release, not for a build with the version "dev".
Does not read API tokens, keys, or saved settings.

Example:
  secrex --update

In this order:
  1  Asks github.com for the latest release. If it is installed, nothing else
     happens
  2  Downloads SHA256SUMS.txt, its signature, and secrex_<tag>_release.txt, and
     checks them with the public key (ML-DSA-65) in the installed program
  3  Compares the sequence number in secrex_<tag>_release.txt with that of the
     installed version. Only a higher one is installed
  4  Downloads the archive for this system and checks its SHA-256
  5  Replaces secrex-verify, then secrex
Before step 5, any problem or Ctrl+C ends the command without a change.

Connection:
  Only github.com and release-assets.githubusercontent.com, with TLS 1.3.
  HTTPS_PROXY, ALL_PROXY, and NO_PROXY are used.

This command installs the latest version without an installed one:
  `+updateCommand+`

Flags:
  -h, --help  Show this help

Exit codes:
  0    Updated, or already the latest release
  2    Wrong arguments, or this program cannot update itself
  3    Network error, or an unexpected answer
  5    The signature, a SHA-256, or the content of the release is wrong, or
       the latest release is not newer than the installed version
  6    The programs or their folder cannot be read or written
  130  Stopped with Ctrl+C or another termination signal
`)
}

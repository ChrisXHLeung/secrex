package cli

import (
	"errors"

	"github.com/ChrisXHLeung/secrex/cli/internal/client"
	"github.com/ChrisXHLeung/secrex/cli/internal/crypto"
	"github.com/ChrisXHLeung/secrex/cli/internal/filesafe"
	"github.com/ChrisXHLeung/secrex/cli/internal/protocol"
	"github.com/ChrisXHLeung/secrex/cli/internal/transport"
)

// Named process exit codes documented in --help and README.md.
const (
	// ExitOK indicates the command succeeded.
	ExitOK = 0
	// ExitUsage indicates invalid CLI arguments, input format, URL/origin validation, or payload limit error.
	ExitUsage = 2
	// ExitNetwork indicates a DNS, proxy, TLS/certificate, timeout, redirect, or transport error.
	ExitNetwork = 3
	// ExitServer indicates a Secrex API business or state error (e.g., 404/409/429/503).
	ExitServer = 4
	// ExitCrypto indicates AEAD authentication/decryption failure, decompression failure, bundle integrity error, or a
	// release that is not verified or not newer.
	ExitCrypto = 5
	// ExitFile indicates local file I/O error, output safety restriction, or attachment path-safety rejection.
	ExitFile = 6
	// ExitEmail indicates the secret was created, but its email was not sent or could not be confirmed.
	ExitEmail = 7
	// ExitInterrupted indicates that 'secrex receive --wait', 'secrex -it', or 'secrex --update' was stopped with Ctrl+C or
	// another termination signal.
	ExitInterrupted = 130
)

// Error pairs a safe user-facing message with a deterministic CLI exit code.
type Error struct {
	Code    int
	Message string
	Err     error
	// Skew says whether a version difference may be the reason.
	Skew client.Skew
}

// VersionSkew is for client.SkewOf.
func (e *Error) VersionSkew() client.Skew { return e.Skew }

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "command failed"
}

func (e *Error) Unwrap() error {
	return e.Err
}

// ClassifyError maps any error returned by internal packages to a documented CLI exit code.
func ClassifyError(err error) int {
	if err == nil {
		return ExitOK
	}

	var cliErr *Error
	if errors.As(err, &cliErr) {
		return cliErr.Code
	}

	var transportErr *transport.Error
	if errors.As(err, &transportErr) {
		return ExitNetwork
	}

	var serverErr *client.ServerError
	if errors.As(err, &serverErr) || errors.Is(err, client.ErrNoPresetKeys) {
		return ExitServer
	}

	if errors.Is(err, crypto.ErrAuthFailed) ||
		errors.Is(err, crypto.ErrInvalidBundle) ||
		errors.Is(err, crypto.ErrInvalidEncoding) {
		return ExitCrypto
	}

	if errors.Is(err, filesafe.ErrUnsafeAttachmentName) ||
		errors.Is(err, filesafe.ErrPathEscape) ||
		errors.Is(err, filesafe.ErrFileExists) ||
		errors.Is(err, filesafe.ErrInputTooLarge) {
		return ExitFile
	}

	if errors.Is(err, crypto.ErrInvalidInput) ||
		errors.Is(err, protocol.ErrInvalidOrigin) ||
		errors.Is(err, protocol.ErrInvalidEndpoint) ||
		errors.Is(err, protocol.ErrInvalidShareLink) ||
		errors.Is(err, protocol.ErrInvalidLifetime) ||
		errors.Is(err, protocol.ErrInvalidRevokeCode) ||
		errors.Is(err, protocol.ErrInvalidSessionRecord) {
		return ExitUsage
	}

	return ExitUsage
}

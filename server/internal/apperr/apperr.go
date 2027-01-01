// Package apperr has the errors that are an answer, and the short codes that are safe to log for all others.
package apperr

import (
	"errors"
	"regexp"
	"syscall"

	"github.com/ChrisXHLeung/secrex/server/internal/database"
)

// Error is an error that the caller gets to see.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func New(status int, message string) *Error {
	return &Error{Status: status, Message: message}
}

var numbers = map[syscall.Errno]string{
	syscall.EACCES: "EACCES", syscall.EBUSY: "EBUSY", syscall.EDQUOT: "EDQUOT", syscall.EEXIST: "EEXIST",
	syscall.EINVAL: "EINVAL", syscall.EIO: "EIO", syscall.EISDIR: "EISDIR", syscall.ELOOP: "ELOOP",
	syscall.EMFILE: "EMFILE", syscall.ENFILE: "ENFILE", syscall.ENOENT: "ENOENT", syscall.ENOSPC: "ENOSPC",
	syscall.ENOTDIR: "ENOTDIR", syscall.ENOTEMPTY: "ENOTEMPTY", syscall.EPERM: "EPERM", syscall.EROFS: "EROFS",
}

var sqliteName = regexp.MustCompile(`^SQLITE(_[A-Z]+)?$`)

// Code returns a short code that says what went wrong, with the names that the Node.js server used. The message of an error
// can repeat an address, a key or a path, so it is never used.
func Code(err error) string {
	if name := database.ErrorName(err); sqliteName.MatchString(name) {
		return name
	}
	var number syscall.Errno
	if errors.As(err, &number) {
		if name, ok := numbers[number]; ok {
			return name
		}
	}
	return "Error"
}

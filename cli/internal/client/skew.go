package client

import "errors"

// Skew says which side may be too old, or lacks a feature, when a request fails for that reason.
type Skew int

const (
	// NoSkew means that the versions have nothing to do with the error.
	NoSkew Skew = iota
	// ServerOutdated means that both servers have the feature, and that an older version of the server may lack it.
	ServerOutdated
	// ServerWithoutAccounts means that only the closed-source server has the feature, and that an older version of it may
	// lack it.
	ServerWithoutAccounts
	// CLIOutdated means that this CLI is too old.
	CLIOutdated
)

// SkewOf returns the first version problem in the chain of err. Errors of other packages take part with a method
// VersionSkew.
func SkewOf(err error) Skew {
	for ; err != nil; err = errors.Unwrap(err) {
		if e, ok := err.(interface{ VersionSkew() Skew }); ok && e.VersionSkew() != NoSkew {
			return e.VersionSkew()
		}
	}
	return NoSkew
}

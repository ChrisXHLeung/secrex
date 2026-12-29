package main

import (
	"io"
	"os"

	"filippo.io/age"
	"filippo.io/age/agessh"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	r, err := agessh.ParseRecipient(os.Args[1])
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	plain, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	w, err := age.Encrypt(os.Stdout, r)
	if err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	if _, err := w.Write(plain); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	if err := w.Close(); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
}

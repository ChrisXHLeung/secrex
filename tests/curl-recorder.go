// A curl stand-in for CI: it adds a line with its arguments and environment to the file named by CURL_RECORD,
// then runs the real curl named by REAL_CURL.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

func record() error {
	data, err := json.Marshal(map[string][]string{"args": os.Args[1:], "env": os.Environ()})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(os.Getenv("CURL_RECORD"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}

func main() {
	if err := record(); err != nil {
		fmt.Fprintln(os.Stderr, "curl recorder failed")
		os.Exit(125)
	}
	cmd := exec.Command(os.Getenv("REAL_CURL"), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.ExitCode())
	}
	if err != nil {
		os.Exit(125)
	}
}

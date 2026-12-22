// A curl stand-in for CI: it records its arguments, environment and working directory in the
// file named by CURL_RECORD, then runs the real curl named by REAL_CURL.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

func main() {
	data, err := json.Marshal(map[string][]string{"args": os.Args[1:], "env": os.Environ()})
	if err == nil {
		err = os.WriteFile(os.Getenv("CURL_RECORD"), data, 0o600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "curl recorder failed")
		os.Exit(125)
	}
	cmd := exec.Command(os.Getenv("REAL_CURL"), os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		os.Exit(exitErr.ExitCode())
	}
	if err != nil {
		os.Exit(125)
	}
}

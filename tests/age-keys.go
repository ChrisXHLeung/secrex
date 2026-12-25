// Reports for every line of stdin whether age accepts it as a post-quantum public key, as a JSON list. CI compares
// this with the answers of server/, which checks such keys with code of its own.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"filippo.io/age"
)

func main() {
	accepted := []bool{}
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		_, err := age.ParseHybridRecipient(lines.Text())
		accepted = append(accepted, err == nil)
	}
	if err := errors.Join(lines.Err(), json.NewEncoder(os.Stdout).Encode(accepted)); err != nil {
		fmt.Fprintln(os.Stderr, "age key check failed")
		os.Exit(1)
	}
}

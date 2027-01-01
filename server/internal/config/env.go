package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Env has the environment variables of the process and those of a file. A variable of the process comes before one with the
// same name in the file.
type Env struct {
	file map[string]string
}

// LoadEnv reads the file, unless the path is empty.
func LoadEnv(path string) (*Env, error) {
	if path == "" {
		return &Env{}, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("Cannot read the env file: %w", cause(err))
	}
	defer file.Close()
	values, err := parse(file)
	if err != nil {
		return nil, err
	}
	return &Env{file: values}, nil
}

func (e *Env) Lookup(name string) (string, bool) {
	if value, ok := os.LookupEnv(name); ok {
		return value, true
	}
	value, ok := e.file[name]
	return value, ok
}

// Take returns a variable and forgets it, also in the environment of the process.
func (e *Env) Take(name string) string {
	value, _ := e.Lookup(name)
	os.Unsetenv(name)
	delete(e.file, name)
	return value
}

// parse follows the rules of "docker run --env-file", so that one file works for both: a value is everything after the first
// "=", with quotes and spaces, and a name without "=" is for a variable of the process. The errors name only the line, because
// its text may be a key.
func parse(reader io.Reader) (map[string]string, error) {
	values := map[string]string{}
	lines := bufio.NewScanner(reader)
	number := 0
	for lines.Scan() {
		number++
		problem := func(text string) error { return fmt.Errorf("Invalid env file, line %d: %s", number, text) }
		line := lines.Text()
		if !utf8.ValidString(line) {
			return nil, problem("it is not UTF-8")
		}
		if number == 1 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" || line[0] == '#' {
			continue
		}
		name, value, given := strings.Cut(line, "=")
		switch {
		case name == "":
			return nil, problem("the name is missing")
		case strings.ContainsAny(name, " \t"):
			return nil, problem("the name has a space")
		case given:
			values[name] = value
		}
	}
	if err := lines.Err(); errors.Is(err, bufio.ErrTooLong) {
		return nil, fmt.Errorf("Invalid env file, line %d: it is too long", number+1)
	} else if err != nil {
		return nil, fmt.Errorf("Cannot read the env file: %w", cause(err))
	}
	return values, nil
}

// Without the path around it.
func cause(err error) error {
	if inner := errors.Unwrap(err); inner != nil {
		return inner
	}
	return err
}

package config

import (
	"maps"
	"strings"
	"testing"
)

// The answers are those of "docker run --env-file".
func TestEnvFileIsReadLikeDockerReadsIt(t *testing.T) {
	const file = "\uFEFFFIRST=1\r\n" +
		"# comment\n" +
		"  # comment\n" +
		"\n" +
		"  INDENTED=yes\n" +
		"QUOTED=\"a b\"\n" +
		"SPACES= a b \n" +
		"HASH=a # b\n" +
		"EQUALS=a=b\n" +
		"LITERAL=$HOME $(id) `id`\n" +
		"EMPTY=\n" +
		"ONLY_A_NAME\n" +
		"TWICE=1\n" +
		"TWICE=2"
	got, err := parse(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"FIRST": "1", "INDENTED": "yes", "QUOTED": `"a b"`, "SPACES": " a b ", "HASH": "a # b", "EQUALS": "a=b",
		"LITERAL": "$HOME $(id) `id`", "EMPTY": "", "TWICE": "2",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestBrokenEnvFileNamesOnlyTheLine(t *testing.T) {
	for _, line := range []string{"=hidden", "hidden name=hidden", "KEY=hidden\xFF", "KEY=hidden" + strings.Repeat("x", 1<<16)} {
		_, err := parse(strings.NewReader("FIRST=1\n" + line + "\n"))
		if err == nil || !strings.Contains(err.Error(), "line 2:") || strings.Contains(err.Error(), "hidden") {
			t.Errorf("got %v", err)
		}
	}
}

func TestProcessComesBeforeTheFile(t *testing.T) {
	t.Setenv("SECREX_TEST", "process")
	env := &Env{file: map[string]string{"SECREX_TEST": "file"}}
	if value := env.Take("SECREX_TEST"); value != "process" {
		t.Errorf("got %q", value)
	}
	if value, ok := env.Lookup("SECREX_TEST"); ok {
		t.Errorf("still has %q", value)
	}
}

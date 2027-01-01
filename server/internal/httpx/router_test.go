package httpx

import (
	"fmt"
	"testing"
)

// printed stands for a value with something secret in it.
type printed struct{ used *bool }

func (p printed) Error() string                  { *p.used = true; return "secret" }
func (p printed) Format(state fmt.State, _ rune) { *p.used = true; fmt.Fprint(state, "secret") }

func TestPanicValueIsNeverWritten(t *testing.T) {
	used := false
	err := safely(func(*Ctx) error { panic(printed{&used}) }, nil)
	if err == nil || err.Error() != "panic: httpx.printed" {
		t.Error("the error does not have just the type")
	}
	if used {
		t.Error("the value was asked for its text")
	}
}

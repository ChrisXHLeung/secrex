package argon

import (
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

// Otherwise hashes one after the other in the same slot add up.
func TestMemoryOfAHashIsFreeAfterIt(t *testing.T) {
	used := func(what string) {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		if stats.HeapAlloc >= memory<<10/2 {
			t.Errorf("%s left %d MiB", what, stats.HeapAlloc>>20)
		}
	}
	hash := Hash("password")
	used("Hash")
	if !Verify(hash, "password") {
		t.Error("the hash does not match")
	}
	used("Verify")
}

func TestMemoryIsGivenBackOnceWhenNoHashFollows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		released := 0
		hashing := idle{release: func() { released++ }}
		after := func(wait time.Duration, want int, when string) {
			t.Helper()
			time.Sleep(wait)
			synctest.Wait()
			if released != want {
				t.Fatalf("%s: given back %d times, want %d", when, released, want)
			}
		}
		hashing.begin()
		hashing.begin()
		hashing.end()
		after(time.Minute, 0, "while another hash runs")
		hashing.end()
		after(idleTime-1, 0, "just before the time is up")
		hashing.begin()
		after(time.Minute, 0, "while the next hash runs")
		hashing.end()
		after(idleTime, 1, "after the last hash")
		after(time.Minute, 1, "later")
		hashing.begin()
		hashing.end()
		hashing.stop()
		after(time.Minute, 1, "after the stop")
	})
}

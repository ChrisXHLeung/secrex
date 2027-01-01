package argon

import (
	"runtime/debug"
	"sync"
	"time"
)

// Hashes that follow each other faster than this reuse the same memory, which is quicker than getting it from the system again.
const idleTime = 5 * time.Second

var hashing = idle{release: debug.FreeOSMemory}

// Stop gives no more memory back, and waits if that is happening right now.
func Stop() { hashing.stop() }

// idle gives free memory back to the system once no hash has run for a while. Go would keep it until its next garbage
// collection, which takes up to two minutes if nothing else happens.
type idle struct {
	release func()

	mu      sync.Mutex
	running int
	timer   *time.Timer
	stopped bool
	// Releases that have begun.
	releasing sync.WaitGroup
}

func (i *idle) begin() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.running++
	if i.timer != nil {
		i.timer.Stop()
	}
}

func (i *idle) end() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.running--; i.running == 0 && !i.stopped {
		i.timer = time.AfterFunc(idleTime, i.expired)
	}
}

func (i *idle) expired() {
	i.mu.Lock()
	// A hash may have begun just when the time was up.
	if i.running > 0 || i.stopped {
		i.mu.Unlock()
		return
	}
	i.releasing.Add(1)
	// A hash that begins from now on does not wait: only memory that nobody uses is given back.
	i.mu.Unlock()
	defer i.releasing.Done()
	i.release()
}

func (i *idle) stop() {
	i.mu.Lock()
	i.stopped = true
	if i.timer != nil {
		i.timer.Stop()
	}
	i.mu.Unlock()
	i.releasing.Wait()
}

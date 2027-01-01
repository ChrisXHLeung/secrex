package limit

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestRequestsAtTheSameTimeStayWithinTheLimit(t *testing.T) {
	limiter := New(10, func() int64 { return 1 })
	var accepted atomic.Int64
	var group sync.WaitGroup
	for range 200 {
		group.Go(func() {
			if limiter.Take("client") == 0 {
				accepted.Add(1)
			}
		})
	}
	group.Wait()
	if accepted.Load() != 10 {
		t.Fatalf("accepted %d", accepted.Load())
	}
}

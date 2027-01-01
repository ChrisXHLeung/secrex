// Package limit counts the requests of each client in windows of one minute. Addresses are kept only in memory: never log or
// store them.
package limit

import (
	"container/list"
	"net/netip"
	"sync"
)

const (
	windowTime = 60_000
	maxClients = 10_000
)

// Limiter has a count for each client.
type Limiter struct {
	limit int64
	// The time in milliseconds.
	clock func() int64

	mu sync.Mutex
	// The windows, from the one that began first.
	order   list.List
	windows map[string]*list.Element
}

type window struct {
	client       string
	start, count int64
}

// Also true if the clock was set back.
func (w *window) over(now int64) bool { return now < w.start || now-w.start >= windowTime }

// New makes a limiter for this many requests per minute.
func New(limit int64, clock func() int64) *Limiter {
	return &Limiter{limit: limit, clock: clock, windows: map[string]*list.Element{}}
}

// Take counts one request. It returns 0 if that is within the limit, and otherwise the number of seconds to wait.
func (l *Limiter) Take(client string) int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	element := l.windows[client]
	if element == nil || element.Value.(*window).over(now) {
		if element != nil {
			l.remove(element)
		}
		l.makeRoom(now)
		element = l.order.PushBack(&window{client: client, start: now})
		l.windows[client] = element
	}
	current := element.Value.(*window)
	if current.count >= l.limit {
		return max(1, (current.start+windowTime-now+999)/1000)
	}
	current.count++
	return 0
}

// Forgets every window that is over and, if there are still too many, the oldest ones.
func (l *Limiter) makeRoom(now int64) {
	for element := l.order.Front(); element != nil; element = l.order.Front() {
		if !element.Value.(*window).over(now) && len(l.windows) < maxClients {
			return
		}
		l.remove(element)
	}
}

func (l *Limiter) remove(element *list.Element) {
	delete(l.windows, element.Value.(*window).client)
	l.order.Remove(element)
}

// Client returns what counts as one client: an IPv4 address, or the /64 network of an IPv6 address. Anything else, which only
// a misconfigured proxy can send, counts as one client together.
func Client(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return "unknown"
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is4() {
		return ip.String()
	}
	network, _ := ip.Prefix(64)
	return network.String()
}

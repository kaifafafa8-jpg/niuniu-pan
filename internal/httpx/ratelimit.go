package httpx

import (
	"sync"
	"time"
)

// Limiter is an in-memory fixed-window counter. The whole map is dropped when the window rolls,
// so memory is bounded by the number of distinct keys seen in one window.
type Limiter struct {
	mu     sync.Mutex
	max    int
	period time.Duration
	now    func() time.Time
	window int64
	counts map[string]int
}

func NewLimiter(max int, period time.Duration, now func() time.Time) *Limiter {
	return &Limiter{max: max, period: period, now: now, counts: map[string]int{}}
}

func (l *Limiter) Exceeded(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	return l.counts[key] >= l.max
}

// Hit counts one event and reports whether the key is now over the limit, atomically,
// so concurrent requests cannot all slip under it.
func (l *Limiter) Hit(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	l.counts[key]++
	return l.counts[key] > l.max
}

func (l *Limiter) roll() {
	if w := l.now().UnixNano() / int64(l.period); w != l.window {
		l.window = w
		l.counts = map[string]int{}
	}
}

// Reserve counts one attempt before it is evaluated, atomically, so parallel attempts cannot all pass a
// check; it reports whether the key is now over the limit and the window the attempt was counted in.
func (l *Limiter) Reserve(key string) (over bool, window int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	l.counts[key]++
	return l.counts[key] > l.max, l.window
}

// Release takes back a reservation that turned out not to count (e.g. a successful login). A reservation
// from a window that has since rolled is already gone and is ignored.
func (l *Limiter) Release(key string, window int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.roll()
	if window == l.window && l.counts[key] > 0 {
		l.counts[key]--
	}
}

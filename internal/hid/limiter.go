package hid

import (
	"sync"
	"time"
)

// Limiter enforces a minimum interval between consecutive operations.
// Overloading the configuration channel stalls it until USB re-enumeration,
// so every request to the device must go through a Limiter.
type Limiter struct {
	mu    sync.Mutex
	min   time.Duration
	last  time.Time
	now   func() time.Time
	sleep func(time.Duration)
}

func NewLimiter(min time.Duration) *Limiter {
	return &Limiter{min: min, now: time.Now, sleep: time.Sleep}
}

// Do waits until at least min has passed since the previous call finished,
// then runs f. Calls are serialised.
func (l *Limiter) Do(f func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.last.IsZero() {
		if wait := l.min - l.now().Sub(l.last); wait > 0 {
			l.sleep(wait)
		}
	}
	err := f()
	l.last = l.now()
	return err
}

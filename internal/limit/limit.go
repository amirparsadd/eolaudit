// Package limit provides a tiny interval-based rate limiter so eolaudit stays
// polite with the public APIs it queries.
package limit

import (
	"context"
	"sync"
	"time"
)

// L allows at most one call per Interval.
type L struct {
	mu       sync.Mutex
	next     time.Time
	interval time.Duration
}

// New builds a limiter allowing perSecond calls per second (0 → unlimited).
func New(perSecond float64) *L {
	if perSecond <= 0 {
		return &L{interval: 0}
	}
	return &L{interval: time.Duration(float64(time.Second) / perSecond)}
}

// Wait blocks until the next slot is available or ctx is done.
func (l *L) Wait(ctx context.Context) error {
	if l.interval <= 0 {
		return ctx.Err()
	}
	l.mu.Lock()
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	wait := l.next.Sub(now)
	l.next = l.next.Add(l.interval)
	l.mu.Unlock()
	if wait <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

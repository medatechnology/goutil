// Package medattlmap provides a per-process expiring cache, not a durable store.
package medattlmap

import (
	"sync"
	"time"
)

const (
	DEFAULT_TICKER_TTL time.Duration = 5 * time.Second
	DEFAULT_TTL        time.Duration = 5 * time.Minute
)

type item struct {
	value      interface{}
	expiration time.Time
}
type Option func(*TTLMap)

// WithMaxEntries bounds the cache by evicting the earliest-expiring entry when full.
// Zero or negative values preserve the legacy unlimited capacity.
func WithMaxEntries(n int) Option { return func(t *TTLMap) { t.maxEntries = n } }

// WithClock supplies the time source; it must be safe for concurrent calls.
func WithClock(now func() time.Time) Option {
	return func(t *TTLMap) {
		if now != nil {
			t.now = now
		}
	}
}

type TTLMap struct {
	mu         sync.Mutex
	m          map[string]item
	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	ticker     *time.Ticker
	stop       chan struct{}
	done       chan struct{}
	stopOnce   sync.Once
}

func NewTTLMap(ttl, tickttl time.Duration) *TTLMap {
	return NewTTLMapWithOptions(ttl, tickttl)
}

// NewTTLMapWithOptions retains NewTTLMap defaults and supports a bounded cache.
func NewTTLMapWithOptions(ttl, tickttl time.Duration, options ...Option) *TTLMap {
	if ttl <= 0 {
		ttl = DEFAULT_TTL
	}
	if tickttl <= 0 {
		tickttl = DEFAULT_TICKER_TTL
	}
	t := &TTLMap{m: make(map[string]item), ttl: ttl, now: time.Now,
		ticker: time.NewTicker(tickttl), stop: make(chan struct{}), done: make(chan struct{})}
	for _, option := range options {
		if option != nil {
			option(t)
		}
	}
	go t.cleanup()
	return t
}

func (t *TTLMap) Put(key string, ttl time.Duration, value interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if ttl == 0 {
		ttl = t.ttl
	}
	if ttl < 0 {
		delete(t.m, key)
		return
	}
	if t.maxEntries > 0 {
		t.expire(now)
		if _, exists := t.m[key]; !exists && len(t.m) >= t.maxEntries {
			var oldest string
			var deadline time.Time
			for k, v := range t.m {
				if deadline.IsZero() || v.expiration.Before(deadline) {
					oldest, deadline = k, v.expiration
				}
			}
			delete(t.m, oldest)
		}
	}
	t.m[key] = item{value: value, expiration: now.Add(ttl)}
}

// Map returns a snapshot of live values, not internal cache entries.
// Mutable values themselves remain owned by the caller.
func (t *TTLMap) Map() map[string]interface{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expire(t.now())
	values := make(map[string]interface{}, len(t.m))
	for k, v := range t.m {
		values[k] = v.value
	}
	return values
}

func (t *TTLMap) Len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expire(t.now())
	return len(t.m)
}

// Touch extends a live entry by the default TTL without resurrecting deleted entries.
func (t *TTLMap) Touch(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	it, ok := t.m[key]
	if !ok {
		return false
	}
	if !now.Before(it.expiration) {
		delete(t.m, key)
		return false
	}
	it.expiration = now.Add(t.ttl)
	t.m[key] = it
	return true
}

func (t *TTLMap) Get(key string) (interface{}, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	it, ok := t.m[key]
	if !ok {
		return nil, false
	}
	if !t.now().Before(it.expiration) {
		delete(t.m, key)
		return nil, false
	}
	return it.value, true
}

func (t *TTLMap) Delete(key string) { t.mu.Lock(); defer t.mu.Unlock(); delete(t.m, key) }

// expire runs with mu held so cleanup cannot delete a concurrent replacement.
func (t *TTLMap) expire(now time.Time) {
	for k, v := range t.m {
		if !now.Before(v.expiration) {
			delete(t.m, k)
		}
	}
}

func (t *TTLMap) cleanup() {
	defer close(t.done)
	defer t.ticker.Stop()
	for {
		select {
		case <-t.ticker.C:
			t.mu.Lock()
			t.expire(t.now())
			t.mu.Unlock()
		case <-t.stop:
			return
		}
	}
}

// Stop is safe to call repeatedly or concurrently and waits for cleanup to finish.
// Existing entries can still be accessed; reads continue checking expiration.
func (t *TTLMap) Stop() { t.stopOnce.Do(func() { close(t.stop) }); <-t.done }

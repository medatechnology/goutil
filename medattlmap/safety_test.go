package medattlmap

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExpirySnapshotsAndCapacity(t *testing.T) {
	var millis atomic.Int64
	millis.Store(1000)
	m := NewTTLMapWithOptions(time.Second, time.Hour, WithMaxEntries(2), WithClock(func() time.Time { return time.UnixMilli(millis.Load()) }))
	defer m.Stop()
	m.Put("expired", 10*time.Millisecond, "old")
	m.Put("keep", 0, "live")
	snapshot := m.Map()
	if snapshot["keep"] != "live" {
		t.Fatalf("snapshot exposes internal entries: %v", snapshot)
	}
	delete(snapshot, "keep")
	if _, ok := m.Get("keep"); !ok {
		t.Fatal("snapshot changed cache")
	}
	millis.Store(1010)
	if m.Touch("expired") {
		t.Fatal("Touch resurrected expired value")
	}
	if m.Len() != 1 {
		t.Fatal("Len includes expired values")
	}
	m.Put("later", 2*time.Second, "later")
	m.Put("new", 3*time.Second, "new")
	if m.Len() != 2 {
		t.Fatal("capacity exceeded")
	}
	if _, ok := m.Get("keep"); ok {
		t.Fatal("earliest-expiring entry was not evicted")
	}
	m.Put("new", 0, "replacement")
	if v, ok := m.Get("later"); !ok || v != "later" {
		t.Fatal("updating existing entry evicted another value")
	}
	millis.Store(5000)
	if m.Len() != 0 || len(m.Map()) != 0 {
		t.Fatal("expired entries survive snapshots")
	}
}

func TestConcurrentOperationsAndStop(t *testing.T) {
	m := NewTTLMapWithOptions(time.Minute, time.Millisecond, WithMaxEntries(32))
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for n := 0; n < 1000; n++ {
				key := fmt.Sprint(g)
				m.Put(key, 0, n)
				m.Touch(key)
				m.Get(key)
				m.Map()
				m.Len()
				m.Delete(key)
			}
		}(g)
	}
	wg.Wait()
	m.Put("final", 0, "current")
	for n := 0; n < 16; n++ {
		wg.Add(1)
		go func() { defer wg.Done(); m.Stop() }()
	}
	wg.Wait()
	if v, ok := m.Get("final"); !ok || v != "current" {
		t.Fatal("Stop lost a live value")
	}
}

func TestNonPositiveConstructorIntervals(t *testing.T) {
	m := NewTTLMap(-time.Second, -time.Second)
	defer m.Stop()
	m.Put("key", 0, "value")
	if _, ok := m.Get("key"); !ok {
		t.Fatal("defaults not applied")
	}
	m.Put("key", -time.Second, "expired")
	if _, ok := m.Get("key"); ok {
		t.Fatal("negative item TTL must expire immediately")
	}
}

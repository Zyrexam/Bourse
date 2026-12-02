package ratelimit

import (
	"testing"
	"time"
)


func TestLimiter(t *testing.T) {
	now := time.Date(2026, 11, 24, 9, 30, 0, 0, time.UTC)
	l := New(2, 3) 
	l.now = func() time.Time { return now }

	allow := func(key string, want bool, wantWait time.Duration) {
		t.Helper()
		if ok, wait := l.Allow(key); ok != want || wait != wantWait {
			t.Fatalf("%s at %s: Allow = %v, %v, want %v, %v", key, now.Format("15:04:05.000"),
				ok, wait, want, wantWait)
		}
	}
	for range 3 {
		allow("alice", true, 0) 
	}
	allow("alice", false, 500*time.Millisecond) 
	allow("bob", true, 0)                       

	now = now.Add(500 * time.Millisecond)
	allow("alice", true, 0)
	allow("alice", false, 500*time.Millisecond)

	now = now.Add(time.Hour) 
	for range 3 {
		allow("alice", true, 0)
	}
	allow("alice", false, 500*time.Millisecond)
}

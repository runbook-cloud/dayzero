package main

import (
	"testing"
	"time"
)

func TestRateLimiterPerClientIsolation(t *testing.T) {
	rl := NewRateLimiter(1, 2)
	now := time.Now()

	if !rl.Allow("client-a", now) {
		t.Fatal("expected 1st request for client-a to be allowed")
	}
	if !rl.Allow("client-a", now) {
		t.Fatal("expected 2nd request for client-a to be allowed")
	}
	if rl.Allow("client-a", now) {
		t.Fatal("expected 3rd immediate request for client-a to be denied")
	}
	if !rl.Allow("client-b", now) {
		t.Fatal("expected client-b to have independent bucket")
	}
	if !rl.Allow("client-a", now.Add(1100*time.Millisecond)) {
		t.Fatal("expected client-a bucket to refill after 1.1s")
	}
}

func TestCircuitBreakerTransitions(t *testing.T) {
	cb := NewCircuitBreaker(2, 200*time.Millisecond)
	now := time.Now()

	cb.RecordFailure(now)
	if ok, _ := cb.Allow(now); !ok {
		t.Fatal("expected closed after 1 failure")
	}
	cb.RecordFailure(now)
	if ok, st := cb.Allow(now); ok || st != "open" {
		t.Fatalf("expected open after 2 failures, got ok=%v state=%s", ok, st)
	}
	later := now.Add(250 * time.Millisecond)
	if ok, st := cb.Allow(later); !ok || st != "half_open" {
		t.Fatalf("expected half_open probe after openDuration, got ok=%v state=%s", ok, st)
	}
	if ok, _ := cb.Allow(later); ok {
		t.Fatal("expected second concurrent half_open probe to be rejected")
	}
	cb.RecordSuccess()
	if ok, st := cb.Allow(later); !ok || st != "closed" {
		t.Fatalf("expected closed after probe success, got ok=%v state=%s", ok, st)
	}
}

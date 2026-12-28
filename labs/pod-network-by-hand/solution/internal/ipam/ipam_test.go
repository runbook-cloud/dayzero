package ipam

import (
	"errors"
	"testing"
)

func TestAllocateReleaseAndExhaustion(t *testing.T) {
	store, err := NewStore(t.TempDir(), "test-net", "10.244.50.0/30")
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if got := store.Gateway().String(); got != "10.244.50.1" {
		t.Fatalf("expected gateway 10.244.50.1, got %s", got)
	}

	// /30 has only one pod IP (.2) after network (.0), gateway (.1), and broadcast (.3).
	ip1, err := store.Allocate("pod-1")
	if err != nil {
		t.Fatalf("allocate pod-1: %v", err)
	}
	if ip1.String() != "10.244.50.2" {
		t.Fatalf("expected 10.244.50.2, got %s", ip1)
	}

	// Idempotent re-allocation for same containerID.
	ip1Again, err := store.Allocate("pod-1")
	if err != nil || ip1Again != ip1 {
		t.Fatalf("expected idempotent allocation %s, got %s (err=%v)", ip1, ip1Again, err)
	}

	// Second distinct container must fail with ErrSubnetExhausted.
	if _, err := store.Allocate("pod-2"); !errors.Is(err, ErrSubnetExhausted) {
		t.Fatalf("expected ErrSubnetExhausted, got %v", err)
	}

	// Release pod-1 (twice for idempotency) and verify pod-2 can now reuse .2.
	if err := store.Release("pod-1"); err != nil {
		t.Fatalf("release pod-1: %v", err)
	}
	if err := store.Release("pod-1"); err != nil {
		t.Fatalf("idempotent release pod-1: %v", err)
	}

	ip2, err := store.Allocate("pod-2")
	if err != nil {
		t.Fatalf("allocate pod-2 after release: %v", err)
	}
	if ip2.String() != "10.244.50.2" {
		t.Fatalf("expected reused 10.244.50.2, got %s", ip2)
	}
}

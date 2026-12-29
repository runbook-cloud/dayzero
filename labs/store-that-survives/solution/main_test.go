package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreWALReplayAndTornTail(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := st.Put("a", "1"); err != nil {
		t.Fatalf("Put a: %v", err)
	}
	if err := st.Put("b", "2"); err != nil {
		t.Fatalf("Put b: %v", err)
	}
	if err := st.Delete("a"); err != nil {
		t.Fatalf("Delete a: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Simulate a torn tail write.
	f, err := os.OpenFile(filepath.Join(dir, "wal.log"), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open wal for append: %v", err)
	}
	_, _ = f.Write([]byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x00})
	_ = f.Close()

	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reopen after torn tail: %v", err)
	}
	defer func() { _ = st2.Close() }()

	if _, ok := st2.Get("a"); ok {
		t.Fatal("expected deleted key a to stay deleted")
	}
	if v, ok := st2.Get("b"); !ok || v != "2" {
		t.Fatalf("expected b=2, got ok=%v v=%q", ok, v)
	}
	if _, _, torn := st2.Stats(); !torn {
		t.Fatal("expected torn_tail_truncated=true")
	}
}

func TestStoreAtomicSnapshotCompactsWAL(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	if err := st.Put("k1", "v1"); err != nil {
		t.Fatalf("Put k1: %v", err)
	}
	if _, err := st.Snapshot(); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	_, walBytes, _ := st.Stats()
	if walBytes != 0 {
		t.Fatalf("expected wal_bytes=0 after snapshot, got %d", walBytes)
	}
	_ = st.Close()

	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatalf("reopen after snapshot: %v", err)
	}
	defer func() { _ = st2.Close() }()
	if v, ok := st2.Get("k1"); !ok || v != "v1" {
		t.Fatalf("expected k1=v1 from snapshot, got ok=%v v=%q", ok, v)
	}
}

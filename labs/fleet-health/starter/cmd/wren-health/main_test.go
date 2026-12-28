package main

import (
	"bytes"
	"testing"
)

func TestStarterUnimplemented(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("expected non-zero exit code from unimplemented starter, got %d", code)
	}
}

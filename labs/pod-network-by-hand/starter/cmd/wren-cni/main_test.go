package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestStarterStubExitsNonZero(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(strings.NewReader("{}"), &stdout, &stderr); code == 0 {
		t.Fatalf("expected starter stub to exit non-zero, got 0")
	}
}

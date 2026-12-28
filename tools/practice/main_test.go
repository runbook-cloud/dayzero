package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func makeSampleDesign(t *testing.T) string {
	t.Helper()
	designsDir := t.TempDir()
	d := filepath.Join(designsDir, "sample-design")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	readme := "# Sample Design\n\nDesign a fleet upgrader for Ledger.\n"
	interviewer := `# Interviewer Guide

<!-- dayzero:facts -->
### topic: fleet-size | aliases: scale, cluster, count, regions, how many
Ledger runs 1,100 clusters across three regions.

### topic: blast-radius | aliases: canary, wave, batch, rollback limit
At most 5 percent of clusters may upgrade simultaneously.

### topic: sla-budget | aliases: slo, downtime, availability, error budget
Control plane upgrades must keep 99.95 percent API availability.
<!-- /dayzero:facts -->

<!-- dayzero:change -->
## 20-Minute Requirement Change
A critical CVE requires patching all 1,100 clusters within 4 hours.
<!-- /dayzero:change -->

<!-- dayzero:scoring -->
## Scoring Guide
Senior answers quantify blast radius and automatic halt gates.
<!-- /dayzero:scoring -->
`
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte(readme), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "interviewer.md"), []byte(interviewer), 0o644); err != nil {
		t.Fatal(err)
	}
	return designsDir
}

func makeSamplePeople(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	questions := `# Behavioural Questions

## Category: Incident Command

### Q01: High-severity outage
Tell me about a time you led an incident with incomplete information.

### Q02: Postmortem follow-through
Describe an action item that prevented a repeat outage.

## Category: Technical Leadership

### Q03: Disagree and commit
Describe a technical disagreement you navigated.
`
	scoring := `# Scoring Rubric
Look for clear ownership, measurable impact, and concrete lessons.
`
	if err := os.WriteFile(filepath.Join(dir, "questions.md"), []byte(questions), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scoring.md"), []byte(scoring), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFreeport(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"freeport", "5"}, nil, &out, &errBuf); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errBuf.String())
	}
	lines := strings.Fields(out.String())
	if len(lines) != 5 {
		t.Fatalf("got %d ports, want 5: %q", len(lines), out.String())
	}
	seen := map[int]bool{}
	for _, s := range lines {
		p, err := strconv.Atoi(s)
		if err != nil || p < 1 || p > 65535 || seen[p] {
			t.Fatalf("invalid or duplicate port %q", s)
		}
		seen[p] = true
		ln, err := net.Listen("tcp", "127.0.0.1:"+s)
		if err == nil {
			_ = ln.Close()
		}
	}

	for _, args := range [][]string{{"freeport"}, {"freeport", "0"}, {"freeport", "101"}, {"freeport", "abc"}} {
		out.Reset()
		errBuf.Reset()
		if code := run(context.Background(), args, nil, &out, &errBuf); code != 2 {
			t.Errorf("args %v: code=%d, want 2", args, code)
		}
	}
}

func TestDesignTimerAndAdvance(t *testing.T) {
	dir := makeSampleDesign(t)

	// Timer expiry using fast tick-ms.
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{
		"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "2", "-change-at", "1", "-tick-ms", "1",
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("timer code=%d stderr=%s", code, errBuf.String())
	}
	got := out.String()
	if !strings.Contains(got, "Design a fleet upgrader") || !strings.Contains(got, "critical CVE") || !strings.Contains(got, "Scoring Guide") {
		t.Errorf("missing expected design sections:\n%s", got)
	}
	if strings.Contains(got, "1,100 clusters across three regions") {
		t.Errorf("facts section leaked during design run:\n%s", got)
	}

	// Early advance via "next" + Enter.
	out.Reset()
	errBuf.Reset()
	code = run(context.Background(), []string{
		"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "45", "-change-at", "20", "-tick-ms", "1000",
	}, strings.NewReader("ignored\nnext\nNEXT\n"), &out, &errBuf)
	if code != 0 || strings.Count(out.String(), "Advancing early.") != 2 {
		t.Fatalf("advance code=%d output=%s stderr=%s", code, out.String(), errBuf.String())
	}
}

func TestDesignInterruptNoSpoilers(t *testing.T) {
	dir := makeSampleDesign(t)

	// Interrupt during phase 1: neither change nor scoring revealed.
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close(); _ = pr.Close() })
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	var out, errBuf bytes.Buffer
	code := run(ctx, []string{
		"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "45", "-change-at", "20",
	}, pr, &out, &errBuf)
	if code != 130 {
		t.Fatalf("interrupt phase 1 code=%d, want 130", code)
	}
	if strings.Contains(out.String(), "critical CVE") || strings.Contains(out.String(), "Scoring Guide") {
		t.Errorf("spoiler leaked on phase 1 interrupt:\n%s", out.String())
	}

	// Interrupt during phase 2: change revealed, scoring NOT revealed.
	ctx2, cancel2 := context.WithCancel(context.Background())
	pr2, pw2 := io.Pipe()
	t.Cleanup(func() { _ = pw2.Close(); _ = pr2.Close() })
	go func() {
		_, _ = pw2.Write([]byte("next\n"))
		time.Sleep(30 * time.Millisecond)
		cancel2()
	}()
	out.Reset()
	errBuf.Reset()
	code = run(ctx2, []string{
		"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "45", "-change-at", "20",
	}, pr2, &out, &errBuf)
	if code != 130 {
		t.Fatalf("interrupt phase 2 code=%d, want 130", code)
	}
	if !strings.Contains(out.String(), "critical CVE") || strings.Contains(out.String(), "Scoring Guide") {
		t.Errorf("unexpected phase 2 interrupt output:\n%s", out.String())
	}
}

func TestDesignValidationErrors(t *testing.T) {
	dir := makeSampleDesign(t)
	badArgs := [][]string{
		{"design", "-designs-dir", dir, "-name", "../escape"},
		{"design", "-designs-dir", dir, "-name", "missing"},
		{"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "10", "-change-at", "10"},
		{"design", "-designs-dir", dir, "-name", "sample-design", "-minutes", "0"},
	}
	for _, args := range badArgs {
		var out, errBuf bytes.Buffer
		if code := run(context.Background(), args, nil, &out, &errBuf); code != 2 {
			t.Errorf("args %v: code=%d, want 2", args, code)
		}
	}

	// README with dayzero marker must be rejected.
	badDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(badDir, "bad"), 0o755)
	_ = os.WriteFile(filepath.Join(badDir, "bad", "README.md"), []byte("<!-- dayzero:facts -->"), 0o644)
	_ = os.WriteFile(filepath.Join(badDir, "bad", "interviewer.md"), []byte(""), 0o644)
	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"design", "-designs-dir", badDir, "-name", "bad"}, nil, &out, &errBuf); code != 2 {
		t.Errorf("marker in README code=%d, want 2", code)
	}

	// Malformed interviewer.md markers.
	_ = os.WriteFile(filepath.Join(badDir, "bad", "README.md"), []byte("# OK\n"), 0o644)
	_ = os.WriteFile(filepath.Join(badDir, "bad", "interviewer.md"), []byte("<!-- /dayzero:facts --><!-- dayzero:facts -->"), 0o644)
	if code := run(context.Background(), []string{"design", "-designs-dir", badDir, "-name", "bad"}, nil, &out, &errBuf); code != 2 {
		t.Errorf("malformed markers code=%d, want 2", code)
	}
}

func TestAskMatchingAndSpoilerSafety(t *testing.T) {
	dir := makeSampleDesign(t)

	cases := []struct {
		topic string
		want  string
	}{
		{"fleet-size", "1,100 clusters"},
		{"clusters", "1,100 clusters"},
		{"What is the blast-radius?!", "At most 5 percent"},
		{"error budget", "99.95 percent"},
		{"canary availability", "At most 5 percent"},
	}
	for _, tc := range cases {
		var out, errBuf bytes.Buffer
		code := run(context.Background(), []string{"ask", "-designs-dir", dir, "-name", "sample-design", "-topic", tc.topic}, nil, &out, &errBuf)
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Errorf("ask %q: code=%d out=%q stderr=%q", tc.topic, code, out.String(), errBuf.String())
		}
		if strings.Contains(out.String(), "critical CVE") || strings.Contains(out.String(), "Scoring Guide") {
			t.Errorf("ask %q leaked non-fact sections: %q", tc.topic, out.String())
		}
	}

	// Miss must NEVER list hidden topics or aliases.
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"ask", "-designs-dir", dir, "-name", "sample-design", "-topic", "quantum billing"}, nil, &out, &errBuf)
	wantMiss := `No specific fact on "quantum billing" in the interviewer notes. State a reasonable assumption and keep going.`
	if code != 0 || strings.TrimSpace(out.String()) != wantMiss {
		t.Errorf("miss output = %q (code %d), want %q", out.String(), code, wantMiss)
	}
	for _, secret := range []string{"fleet-size", "blast-radius", "sla-budget", "CVE", "Scoring"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("miss output leaked %q: %q", secret, out.String())
		}
	}

	// Bad ask invocations.
	for _, args := range [][]string{
		{"ask", "-designs-dir", dir, "-name", "sample-design"},
		{"ask", "-designs-dir", dir, "-name", "unknown", "-topic", "scale"},
	} {
		if code := run(context.Background(), args, nil, &out, &errBuf); code != 2 {
			t.Errorf("args %v: code=%d, want 2", args, code)
		}
	}
}

func TestPeopleCommand(t *testing.T) {
	// Missing questions.md -> clean exit 2 with scheduled message.
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"people", "-people-dir", t.TempDir()}, nil, &out, &errBuf)
	if code != 2 || !strings.Contains(errBuf.String(), "scheduled after Lab 2") {
		t.Fatalf("missing people bank: code=%d stderr=%q", code, errBuf.String())
	}

	dir := makeSamplePeople(t)

	// Exact ID selection + early advance.
	out.Reset()
	errBuf.Reset()
	code = run(context.Background(), []string{"people", "-people-dir", dir, "-id", "Q02", "-minutes", "3"}, strings.NewReader("next\n"), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Q02") || !strings.Contains(out.String(), "Scoring Rubric") {
		t.Fatalf("people Q02: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}

	// Category filter + random pick + fast timer expiry.
	out.Reset()
	errBuf.Reset()
	code = run(context.Background(), []string{"people", "-people-dir", dir, "-category", "incident-command", "-minutes", "1", "-tick-ms", "1"}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Incident Command") || !strings.Contains(out.String(), "Scoring Rubric") {
		t.Fatalf("people category: code=%d out=%q stderr=%q", code, out.String(), errBuf.String())
	}

	// Interrupt exits 130 without revealing scoring.
	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close(); _ = pr.Close() })
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	out.Reset()
	errBuf.Reset()
	code = run(ctx, []string{"people", "-people-dir", dir, "-id", "1", "-minutes", "3"}, pr, &out, &errBuf)
	if code != 130 || strings.Contains(out.String(), "Scoring Rubric") {
		t.Fatalf("people interrupt: code=%d out=%q", code, out.String())
	}

	// Invalid filters / unknown subcommand.
	for _, args := range [][]string{
		{},
		{"bogus"},
		{"people", "-people-dir", dir, "-id", "abc"},
		{"people", "-people-dir", dir, "-category", "no-such-category"},
		{"people", "-people-dir", dir, "-minutes", "0"},
	} {
		out.Reset()
		errBuf.Reset()
		if code := run(context.Background(), args, nil, &out, &errBuf); code != 2 {
			t.Errorf("args %v: code=%d, want 2", args, code)
		}
	}
}

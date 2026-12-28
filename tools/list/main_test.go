package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeLabYAML(t *testing.T, labsDir, name, content string) {
	t.Helper()
	dir := filepath.Join(labsDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lab.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeSampleLabs(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeLabYAML(t, dir, "fleet-health", `
name: fleet-health
number: 1
title: "Check fleet health across many clusters"
track: core
level: intermediate
hours: "3-5"
status: ready
language: go
needs:
  docker: true
  kind: true
  vcluster: true
  lima: false
  kwok: false
  ram_gb: 3
  tools: [kind, kubectl, helm]
test_timeout: 6m
verify_clean_reprovision: true
ci:
  verify: true
  vm_validate: false
  skip_reason: ""
exams:
  - pca/instrumentation-exporters/client-libraries
`)
	writeLabYAML(t, dir, "pod-network-by-hand", `
name: pod-network-by-hand
number: 4
title: "Build a CNI plugin"
track: core
level: advanced
hours: 6
status: planned
language: go
needs:
  docker: false
  kind: false
  vcluster: false
  lima: true
  kwok: false
  ram_gb: 2.5
  tools: [limactl]
ci:
  verify: false
  vm_validate: true
  skip_reason: "Requires Lima VM"
exams:
  - cca/ebpf/role-in-cilium
`)
	writeLabYAML(t, dir, "triage-assistant", `
name: triage-assistant
number: 13
title: "Triage assistant"
track: extended
level: foundational
hours: "4"
status: planned
language: go
needs:
  docker: false
  kind: false
  vcluster: false
  lima: false
  kwok: false
  ram_gb: 0
ci:
  verify: true
`)
	writeLabYAML(t, dir, "docker-only-lab", `
name: docker-only-lab
number: 20
title: "Docker only"
track: certification
level: intermediate
hours: "3"
status: planned
language: yaml
needs:
  docker: true
  ram_gb: 1
ci:
  verify: true
exams:
  - cnpe/platform-apis/design-create-crds
`)
	// Hidden and underscore directories must be ignored.
	if err := os.MkdirAll(filepath.Join(dir, "_shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestListAndFilters(t *testing.T) {
	dir := makeSampleLabs(t)

	var out, errBuf bytes.Buffer
	if code := run([]string{"-labs-dir", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errBuf.String())
	}
	got := out.String()
	for _, want := range []string{
		"NUM", "LAB", "TRACK", "LEVEL", "HOURS", "NEEDS", "RAM", "STATUS",
		"fleet-health", "kind,vcluster", "3G", "ready",
		"pod-network-by-hand", "lima", "2.5G", "planned",
		"triage-assistant", "none", "<1G",
		"docker-only-lab", "docker", "1G",
		"Ready: 1 / 4 | Planned: 3 / 4",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	// Verify ascending sort order.
	if strings.Index(got, "fleet-health") > strings.Index(got, "pod-network-by-hand") ||
		strings.Index(got, "pod-network-by-hand") > strings.Index(got, "triage-assistant") {
		t.Errorf("labs not sorted by number:\n%s", got)
	}

	cases := []struct {
		name    string
		args    []string
		want    string
		notWant string
	}{
		{"track", []string{"-labs-dir", dir, "-track", "extended"}, "triage-assistant", "fleet-health"},
		{"level", []string{"-labs-dir", dir, "-level", "advanced"}, "pod-network-by-hand", "triage-assistant"},
		{"status", []string{"-labs-dir", dir, "-status", "ready"}, "Ready: 1 / 1 | Planned: 0 / 1", "pod-network-by-hand"},
		{"exam-slug", []string{"-labs-dir", dir, "-exam", "PCA"}, "fleet-health", "docker-only-lab"},
		{"exam-full-tag", []string{"-labs-dir", dir, "-exam", "cnpe/platform-apis/design-create-crds"}, "docker-only-lab", "fleet-health"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out.Reset()
			errBuf.Reset()
			if code := run(tc.args, &out, &errBuf); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, errBuf.String())
			}
			if !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), tc.notWant) {
				t.Errorf("unexpected filtered output:\n%s", out.String())
			}
		})
	}
}

func TestQueryFields(t *testing.T) {
	dir := makeSampleLabs(t)
	cases := []struct {
		lab, field, want string
	}{
		{"fleet-health", "name", "fleet-health"},
		{"fleet-health", "number", "1"},
		{"fleet-health", "title", "Check fleet health across many clusters"},
		{"fleet-health", "track", "core"},
		{"fleet-health", "level", "intermediate"},
		{"fleet-health", "hours", "3-5"},
		{"fleet-health", "status", "ready"},
		{"fleet-health", "language", "go"},
		{"fleet-health", "test_timeout", "6m"},
		{"fleet-health", "verify_clean_reprovision", "true"},
		{"fleet-health", "needs.docker", "true"},
		{"fleet-health", "needs.kind", "true"},
		{"fleet-health", "needs.vcluster", "true"},
		{"fleet-health", "needs.lima", "false"},
		{"fleet-health", "needs.kwok", "false"},
		{"fleet-health", "needs.ram_gb", "3"},
		{"fleet-health", "needs.tools", "kind kubectl helm"},
		{"fleet-health", "ci.verify", "true"},
		{"fleet-health", "ci.vm_validate", "false"},
		{"fleet-health", "ci.skip_reason", ""},
		{"pod-network-by-hand", "test_timeout", "5m"},
		{"pod-network-by-hand", "ci.skip_reason", "Requires Lima VM"},
		{"pod-network-by-hand", "needs.ram_gb", "2.5"},
	}
	for _, tc := range cases {
		var out, errBuf bytes.Buffer
		code := run([]string{"-labs-dir", dir, "-query", tc.lab, "-field", tc.field}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s/%s: code=%d stderr=%s", tc.lab, tc.field, code, errBuf.String())
		}
		if got := strings.TrimSuffix(out.String(), "\n"); got != tc.want {
			t.Errorf("%s/%s = %q, want %q", tc.lab, tc.field, got, tc.want)
		}
	}
}

func TestListErrors(t *testing.T) {
	dir := makeSampleLabs(t)
	usageErrs := [][]string{
		{"-labs-dir", dir, "-track", "bogus"},
		{"-labs-dir", dir, "-level", "bogus"},
		{"-labs-dir", dir, "-status", "bogus"},
		{"-labs-dir", dir, "-query", "fleet-health"},
		{"-labs-dir", dir, "-field", "status"},
		{"-labs-dir", dir, "-query", "no-such-lab", "-field", "status"},
		{"-labs-dir", dir, "-query", "fleet-health", "-field", "no_such_field"},
		{"-labs-dir", dir, "extra-arg"},
		{"-bad-flag"},
	}
	for _, args := range usageErrs {
		var out, errBuf bytes.Buffer
		if code := run(args, &out, &errBuf); code != 2 {
			t.Errorf("args %v: code = %d, want 2 (stderr=%s)", args, code, errBuf.String())
		}
	}

	// Schema errors should exit 1.
	badCases := map[string]string{
		"name-mismatch": "name: wrong\nnumber: 1\ntitle: t\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\n",
		"bad-timeout":   "name: bad-timeout\nnumber: 1\ntitle: t\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\ntest_timeout: nope\n",
		"unknown-key":   "name: unknown-key\nnumber: 1\ntitle: t\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\nextra_bogus: 1\n",
		"invalid-track": "name: invalid-track\nnumber: 1\ntitle: t\ntrack: nope\nlevel: intermediate\nhours: 1\nstatus: ready\n",
		"missing-title": "name: missing-title\nnumber: 1\ntitle: \"\"\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\n",
	}
	for name, content := range badCases {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			writeLabYAML(t, d, name, content)
			var out, errBuf bytes.Buffer
			if code := run([]string{"-labs-dir", d}, &out, &errBuf); code != 1 {
				t.Errorf("%s: list code = %d, want 1", name, code)
			}
			if code := run([]string{"-labs-dir", d, "-query", name, "-field", "status"}, &out, &errBuf); code != 1 {
				t.Errorf("%s: query code = %d, want 1", name, code)
			}
		})
	}

	// Duplicate lab number.
	dupDir := t.TempDir()
	writeLabYAML(t, dupDir, "lab-a", "name: lab-a\nnumber: 1\ntitle: A\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\n")
	writeLabYAML(t, dupDir, "lab-b", "name: lab-b\nnumber: 1\ntitle: B\ntrack: core\nlevel: intermediate\nhours: 1\nstatus: ready\n")
	var out, errBuf bytes.Buffer
	if code := run([]string{"-labs-dir", dupDir}, &out, &errBuf); code != 1 {
		t.Errorf("duplicate number code = %d, want 1", code)
	}

	// Missing labs directory.
	if code := run([]string{"-labs-dir", filepath.Join(t.TempDir(), "missing")}, &out, &errBuf); code != 1 {
		t.Errorf("missing dir code = %d, want 1", code)
	}
}

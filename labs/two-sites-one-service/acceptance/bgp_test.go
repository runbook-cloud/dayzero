package acceptance

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func vmName(t *testing.T) string {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set")
	}
	f, err := os.Open(filepath.Join(stateDir, "vm.env"))
	if err != nil {
		t.Fatalf("open vm.env: %v", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "VM_NAME=") {
			return strings.TrimPrefix(line, "VM_NAME=")
		}
	}
	t.Fatal("VM_NAME not found in vm.env")
	return ""
}

func vmRun(t *testing.T, vm string, args ...string) (string, error) {
	t.Helper()
	cmdArgs := append([]string{"shell", vm, "--", "sudo"}, args...)
	cmd := exec.Command("limactl", cmdArgs...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, fn func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err == nil && ok {
			return
		}
		lastErr = err
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s (last error: %v)", timeout, desc, lastErr)
}

type bgpSummary struct {
	Peers map[string]struct {
		RemoteAS int    `json:"remoteAs"`
		State    string `json:"state"`
		PfxRcd   int    `json:"pfxRcd"`
	} `json:"peers"`
}

func Test01_BGPSessionsEstablished(t *testing.T) {
	vm := vmName(t)

	waitUntil(t, 25*time.Second, "BGP sessions Established for site-a and site-b", func() (bool, error) {
		out, err := vmRun(t, vm, "vtysh", "-N", "upstream", "-c", "show bgp ipv4 unicast summary json")
		if err != nil {
			return false, fmt.Errorf("%v: %s", err, out)
		}
		start := strings.Index(out, "{")
		if start < 0 {
			return false, fmt.Errorf("no JSON object in vtysh output: %s", out)
		}
		var sum bgpSummary
		if err := json.Unmarshal([]byte(out[start:]), &sum); err != nil {
			return false, fmt.Errorf("parse bgp summary json: %v (%s)", err, out)
		}
		pA, okA := sum.Peers["10.10.1.2"]
		pB, okB := sum.Peers["10.10.2.2"]
		if !okA || !okB {
			return false, fmt.Errorf("missing expected peers 10.10.1.2/10.10.2.2 in %+v", sum.Peers)
		}
		if pA.State != "Established" || pB.State != "Established" {
			return false, fmt.Errorf("peer states: site-a=%s site-b=%s", pA.State, pB.State)
		}
		if pA.PfxRcd < 1 || pB.PfxRcd < 1 {
			return false, fmt.Errorf("prefixes received: site-a=%d site-b=%d", pA.PfxRcd, pB.PfxRcd)
		}
		return true, nil
	})
}

func Test02_AnycastECMPReachableAcrossBothSites(t *testing.T) {
	vm := vmName(t)

	// Verify kernel RIB on upstream has ECMP multipath nexthops for both sites.
	waitUntil(t, 15*time.Second, "upstream kernel ECMP route for 203.0.113.10/32 via both sites", func() (bool, error) {
		out, err := vmRun(t, vm, "ip", "netns", "exec", "upstream", "ip", "route", "show", "203.0.113.10/32")
		if err != nil {
			return false, fmt.Errorf("%v: %s", err, out)
		}
		if !strings.Contains(out, "10.10.1.2") || !strings.Contains(out, "10.10.2.2") {
			return false, fmt.Errorf("expected both ECMP nexthops 10.10.1.2 and 10.10.2.2, got: %s", out)
		}
		return true, nil
	})

	// Send 24 HTTP requests from client across distinct ephemeral source ports and verify
	// both site-a and site-b serve traffic via ECMP with zero errors.
	out, err := vmRun(t, vm, "bash", "-c",
		`for i in $(seq 1 24); do ip netns exec client curl -fsS --max-time 2 http://203.0.113.10:8080/ || exit 1; done`)
	if err != nil {
		t.Fatalf("client HTTP probes to anycast VIP failed: %v (%s)", err, out)
	}
	var countA, countB int
	for _, line := range strings.Split(out, "\n") {
		switch strings.TrimSpace(line) {
		case "site-a":
			countA++
		case "site-b":
			countB++
		}
	}
	if countA == 0 || countB == 0 {
		t.Fatalf("expected ECMP traffic across both site-a and site-b, got site-a=%d site-b=%d", countA, countB)
	}
}

func Test03_GracefulWithdrawalAndFailover(t *testing.T) {
	vm := vmName(t)

	// Ensure site-a prefix is always restored on exit even if this test fails.
	t.Cleanup(func() {
		_, _ = vmRun(t, vm, "vtysh", "-N", "site-a",
			"-c", "configure terminal",
			"-c", "router bgp 65101",
			"-c", "address-family ipv4 unicast",
			"-c", "network 203.0.113.10/32")
	})

	// Gracefully withdraw 203.0.113.10/32 from site-a.
	out, err := vmRun(t, vm, "vtysh", "-N", "site-a",
		"-c", "configure terminal",
		"-c", "router bgp 65101",
		"-c", "address-family ipv4 unicast",
		"-c", "no network 203.0.113.10/32")
	if err != nil {
		t.Fatalf("withdraw site-a prefix: %v (%s)", err, out)
	}

	// Verify upstream removes 10.10.1.2 and keeps 10.10.2.2.
	waitUntil(t, 15*time.Second, "upstream route drains site-a and retains site-b only", func() (bool, error) {
		r, err := vmRun(t, vm, "ip", "netns", "exec", "upstream", "ip", "route", "show", "203.0.113.10/32")
		if err != nil {
			return false, fmt.Errorf("%v: %s", err, r)
		}
		if strings.Contains(r, "10.10.1.2") || !strings.Contains(r, "10.10.2.2") {
			return false, fmt.Errorf("expected route via 10.10.2.2 only, got: %s", r)
		}
		return true, nil
	})

	// Verify 10 consecutive client requests all succeed on site-b with zero blackhole.
	out, err = vmRun(t, vm, "bash", "-c",
		`for i in $(seq 1 10); do ip netns exec client curl -fsS --max-time 2 http://203.0.113.10:8080/ || exit 1; done`)
	if err != nil {
		t.Fatalf("client requests failed during site-a withdrawal: %v (%s)", err, out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 10 {
		t.Fatalf("expected 10 responses, got %d (%q)", len(lines), out)
	}
	for i, line := range lines {
		if strings.TrimSpace(line) != "site-b" {
			t.Fatalf("request %d: expected site-b after site-a withdrawal, got %q", i+1, line)
		}
	}
}

func Test04_RestoreBothSitesECMP(t *testing.T) {
	vm := vmName(t)

	// Re-advertise 203.0.113.10/32 on site-a.
	out, err := vmRun(t, vm, "vtysh", "-N", "site-a",
		"-c", "configure terminal",
		"-c", "router bgp 65101",
		"-c", "address-family ipv4 unicast",
		"-c", "network 203.0.113.10/32")
	if err != nil {
		t.Fatalf("re-advertise site-a prefix: %v (%s)", err, out)
	}

	// Verify ECMP restores both nexthops in upstream's kernel FIB.
	waitUntil(t, 15*time.Second, "upstream kernel ECMP route restored via both sites", func() (bool, error) {
		r, err := vmRun(t, vm, "ip", "netns", "exec", "upstream", "ip", "route", "show", "203.0.113.10/32")
		if err != nil {
			return false, fmt.Errorf("%v: %s", err, r)
		}
		if !strings.Contains(r, "10.10.1.2") || !strings.Contains(r, "10.10.2.2") {
			return false, fmt.Errorf("expected both nexthops restored, got: %s", r)
		}
		return true, nil
	})
}

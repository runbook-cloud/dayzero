package acceptance_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const remotePluginPath = "/usr/local/bin/wren-cni"

type vmConfig struct {
	vmName    string
	guestArch string
}

type cniVersionResp struct {
	CNIVersion        string   `json:"cniVersion"`
	SupportedVersions []string `json:"supportedVersions"`
}

type cniAddResp struct {
	CNIVersion string `json:"cniVersion"`
	Interfaces []struct {
		Name    string `json:"name"`
		Sandbox string `json:"sandbox"`
	} `json:"interfaces"`
	IPs []struct {
		Interface int    `json:"interface"`
		Address   string `json:"address"`
		Gateway   string `json:"gateway"`
	} `json:"ips"`
	Routes []struct {
		Dst string `json:"dst"`
		GW  string `json:"gw"`
	} `json:"routes"`
}

type cniErrResp struct {
	CNIVersion string `json:"cniVersion"`
	Code       int    `json:"code"`
	Msg        string `json:"msg"`
}

var (
	deployOnce sync.Once
	deployErr  error
	deployDir  string
)

func TestMain(m *testing.M) {
	code := m.Run()
	if deployDir != "" {
		_ = os.RemoveAll(deployDir)
	}
	os.Exit(code)
}

func requireWorkDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("DAYZERO_WORK_DIR")
	if dir == "" {
		t.Fatal("DAYZERO_WORK_DIR is not set; run tests via make check LAB=pod-network-by-hand")
	}
	return dir
}

func loadVMConfig(t *testing.T) vmConfig {
	t.Helper()
	stateDir := os.Getenv("DAYZERO_STATE_DIR")
	if stateDir == "" {
		t.Fatal("DAYZERO_STATE_DIR is not set; run tests via make check LAB=pod-network-by-hand")
	}
	f, err := os.Open(filepath.Join(stateDir, "vm.env"))
	if err != nil {
		t.Fatalf("open vm.env: %v (run make up LAB=pod-network-by-hand first)", err)
	}
	defer func() { _ = f.Close() }()

	vals := make(map[string]string)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok {
			vals[k] = v
		}
	}
	cfg := vmConfig{vmName: vals["VM_NAME"], guestArch: vals["GUEST_ARCH"]}
	if cfg.vmName == "" || cfg.guestArch == "" {
		t.Fatalf("incomplete vm.env: %+v", cfg)
	}
	return cfg
}

func limaExec(t *testing.T, vm string, script string) (string, error) {
	t.Helper()
	cmd := exec.Command("limactl", "shell", vm, "--", "sudo", "bash", "-c", script)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func limaExecMust(t *testing.T, vm string, script string) string {
	t.Helper()
	out, err := limaExec(t, vm, script)
	if err != nil {
		t.Fatalf("limactl shell %s failed: %v\nscript: %s\noutput:\n%s", vm, err, script, out)
	}
	return out
}

func ensureDeployedPlugin(t *testing.T) vmConfig {
	t.Helper()
	workDir := requireWorkDir(t)
	cfg := loadVMConfig(t)

	deployOnce.Do(func() {
		dir, err := os.MkdirTemp("", "dayzero-wren-cni-bin-*")
		if err != nil {
			deployErr = err
			return
		}
		deployDir = dir
		binPath := filepath.Join(dir, "wren-cni")

		buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/wren-cni")
		buildCmd.Dir = workDir
		buildCmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+cfg.guestArch, "CGO_ENABLED=0")
		if out, err := buildCmd.CombinedOutput(); err != nil {
			deployErr = fmt.Errorf("cross-compile wren-cni for linux/%s: %v\n%s", cfg.guestArch, err, string(out))
			return
		}

		cpCmd := exec.Command("limactl", "copy", binPath, cfg.vmName+":/tmp/wren-cni")
		if out, err := cpCmd.CombinedOutput(); err != nil {
			deployErr = fmt.Errorf("copy wren-cni to VM: %v\n%s", err, string(out))
			return
		}
		instCmd := exec.Command("limactl", "shell", cfg.vmName, "--", "sudo", "install", "-m", "0755", "/tmp/wren-cni", remotePluginPath)
		if out, err := instCmd.CombinedOutput(); err != nil {
			deployErr = fmt.Errorf("install wren-cni in VM: %v\n%s", err, string(out))
			return
		}
	})
	if deployErr != nil {
		t.Fatalf("%v", deployErr)
	}
	return cfg
}

func invokeCNI(t *testing.T, vm string, env map[string]string, stdinJSON string) (string, error) {
	t.Helper()
	args := []string{"shell", vm, "--", "sudo", "env"}
	for k, v := range env {
		args = append(args, k+"="+v)
	}
	args = append(args, remotePluginPath)
	cmd := exec.Command("limactl", args...)
	cmd.Stdin = bytes.NewBufferString(stdinJSON)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func Test01_BuildAndRaceClean(t *testing.T) {
	workDir := requireWorkDir(t)
	cfg := loadVMConfig(t)

	testCmd := exec.Command("go", "test", "-race", "-count=1", "./...")
	testCmd.Dir = workDir
	if out, err := testCmd.CombinedOutput(); err != nil {
		t.Fatalf("go test -race ./... failed: %v\n%s", err, string(out))
	}

	outBin := filepath.Join(t.TempDir(), "wren-cni")
	buildCmd := exec.Command("go", "build", "-o", outBin, "./cmd/wren-cni")
	buildCmd.Dir = workDir
	buildCmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+cfg.guestArch, "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-compile GOOS=linux GOARCH=%s CGO_ENABLED=0 failed: %v\n%s", cfg.guestArch, err, string(out))
	}
}

func Test02_CNIVersionAndInvalidInput(t *testing.T) {
	cfg := ensureDeployedPlugin(t)

	out, err := invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "VERSION"}, "")
	if err != nil {
		t.Fatalf("CNI_COMMAND=VERSION failed: %v\noutput:\n%s", err, out)
	}
	var vr cniVersionResp
	if err := json.Unmarshal([]byte(out), &vr); err != nil {
		t.Fatalf("parse VERSION JSON: %v\noutput:\n%s", err, out)
	}
	if vr.CNIVersion != "1.0.0" {
		t.Errorf("expected cniVersion 1.0.0, got %q", vr.CNIVersion)
	}
	supported := false
	for _, v := range vr.SupportedVersions {
		if v == "1.0.0" {
			supported = true
		}
	}
	if !supported {
		t.Errorf("expected supportedVersions to include 1.0.0, got %v", vr.SupportedVersions)
	}

	// Missing CNI_NETNS on ADD must exit non-zero with valid CNI error JSON.
	badOut, badErr := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "bad-pod",
		"CNI_IFNAME":      "eth0",
	}, `{"cniVersion":"1.0.0","name":"wren-bad","type":"wren-cni","bridge":"wren0","subnet":"10.244.10.0/24","dataDir":"/tmp/wren-bad"}`)
	if badErr == nil {
		t.Fatalf("expected ADD without CNI_NETNS to fail, got success:\n%s", badOut)
	}
	var er cniErrResp
	if err := json.Unmarshal([]byte(badOut), &er); err != nil {
		t.Fatalf("expected CNI error JSON on failure, got parse error %v\noutput:\n%s", err, badOut)
	}
	if er.Code == 0 || er.Msg == "" {
		t.Errorf("expected non-zero error code and non-empty msg, got %+v", er)
	}
}

func Test03_AddCheckAndPodToPodConnectivity(t *testing.T) {
	cfg := ensureDeployedPlugin(t)
	netConf := `{"cniVersion":"1.0.0","name":"wren-t3","type":"wren-cni","bridge":"wren0","subnet":"10.244.10.0/24","dataDir":"/tmp/wren-cni-t3"}`

	limaExecMust(t, cfg.vmName, "rm -rf /tmp/wren-cni-t3 && ip netns del pod-a 2>/dev/null || true; ip netns del pod-b 2>/dev/null || true; ip netns add pod-a && ip netns add pod-b")
	t.Cleanup(func() {
		_, _ = invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "DEL", "CNI_CONTAINERID": "pod-a", "CNI_NETNS": "/var/run/netns/pod-a", "CNI_IFNAME": "eth0"}, netConf)
		_, _ = invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "DEL", "CNI_CONTAINERID": "pod-b", "CNI_NETNS": "/var/run/netns/pod-b", "CNI_IFNAME": "eth0"}, netConf)
		_, _ = limaExec(t, cfg.vmName, "ip netns del pod-a 2>/dev/null || true; ip netns del pod-b 2>/dev/null || true; rm -rf /tmp/wren-cni-t3")
	})

	outA, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-a",
		"CNI_NETNS":       "/var/run/netns/pod-a",
		"CNI_IFNAME":      "eth0",
	}, netConf)
	if err != nil {
		t.Fatalf("ADD pod-a failed: %v\n%s", err, outA)
	}
	var resA cniAddResp
	if err := json.Unmarshal([]byte(outA), &resA); err != nil {
		t.Fatalf("parse ADD pod-a JSON: %v\n%s", err, outA)
	}

	outB, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-b",
		"CNI_NETNS":       "/var/run/netns/pod-b",
		"CNI_IFNAME":      "eth0",
	}, netConf)
	if err != nil {
		t.Fatalf("ADD pod-b failed: %v\n%s", err, outB)
	}
	var resB cniAddResp
	if err := json.Unmarshal([]byte(outB), &resB); err != nil {
		t.Fatalf("parse ADD pod-b JSON: %v\n%s", err, outB)
	}

	if len(resA.IPs) != 1 || len(resB.IPs) != 1 {
		t.Fatalf("expected 1 IP per pod, got pod-a=%+v pod-b=%+v", resA.IPs, resB.IPs)
	}
	ipA := strings.Split(resA.IPs[0].Address, "/")[0]
	ipB := strings.Split(resB.IPs[0].Address, "/")[0]
	if ipA == ipB || ipA == "" || ipB == "" {
		t.Fatalf("expected distinct non-empty pod IPs, got pod-a=%q pod-b=%q", ipA, ipB)
	}
	if resA.IPs[0].Gateway != "10.244.10.1" || resB.IPs[0].Gateway != "10.244.10.1" {
		t.Fatalf("expected gateway 10.244.10.1, got pod-a=%q pod-b=%q", resA.IPs[0].Gateway, resB.IPs[0].Gateway)
	}

	// CHECK must pass for both pods.
	for _, pod := range []string{"pod-a", "pod-b"} {
		if chkOut, err := invokeCNI(t, cfg.vmName, map[string]string{
			"CNI_COMMAND":     "CHECK",
			"CNI_CONTAINERID": pod,
			"CNI_NETNS":       "/var/run/netns/" + pod,
			"CNI_IFNAME":      "eth0",
		}, netConf); err != nil {
			t.Fatalf("CHECK %s failed: %v\n%s", pod, err, chkOut)
		}
	}

	// Bidirectional pod-to-pod ping and gateway ping.
	limaExecMust(t, cfg.vmName, fmt.Sprintf("ip netns exec pod-a ping -c 2 -W 2 %s", ipB))
	limaExecMust(t, cfg.vmName, fmt.Sprintf("ip netns exec pod-b ping -c 2 -W 2 %s", ipA))
	limaExecMust(t, cfg.vmName, "ip netns exec pod-a ping -c 2 -W 2 10.244.10.1")
}

func Test04_CheckDetectsDrift(t *testing.T) {
	cfg := ensureDeployedPlugin(t)
	netConf := `{"cniVersion":"1.0.0","name":"wren-t4","type":"wren-cni","bridge":"wren0","subnet":"10.244.11.0/24","dataDir":"/tmp/wren-cni-t4"}`

	limaExecMust(t, cfg.vmName, "rm -rf /tmp/wren-cni-t4 && ip netns del pod-drift 2>/dev/null || true; ip netns add pod-drift")
	t.Cleanup(func() {
		_, _ = invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "DEL", "CNI_CONTAINERID": "pod-drift", "CNI_NETNS": "/var/run/netns/pod-drift", "CNI_IFNAME": "eth0"}, netConf)
		_, _ = limaExec(t, cfg.vmName, "ip netns del pod-drift 2>/dev/null || true; rm -rf /tmp/wren-cni-t4")
	})

	if out, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-drift",
		"CNI_NETNS":       "/var/run/netns/pod-drift",
		"CNI_IFNAME":      "eth0",
	}, netConf); err != nil {
		t.Fatalf("ADD pod-drift failed: %v\n%s", err, out)
	}

	// Inject drift: delete eth0 inside pod-drift.
	limaExecMust(t, cfg.vmName, "ip netns exec pod-drift ip link del dev eth0")

	if out, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "CHECK",
		"CNI_CONTAINERID": "pod-drift",
		"CNI_NETNS":       "/var/run/netns/pod-drift",
		"CNI_IFNAME":      "eth0",
	}, netConf); err == nil {
		t.Fatalf("expected CHECK to fail after eth0 was deleted, got success:\n%s", out)
	}
}

func Test05_DelIdempotentAndIPAMReuse(t *testing.T) {
	cfg := ensureDeployedPlugin(t)
	// /30 subnet has only 1 usable pod IP (.2) after network (.0), gateway (.1), and broadcast (.3).
	netConf := `{"cniVersion":"1.0.0","name":"wren-t5","type":"wren-cni","bridge":"wren-t5","subnet":"10.244.12.0/30","dataDir":"/tmp/wren-cni-t5"}`

	limaExecMust(t, cfg.vmName, "rm -rf /tmp/wren-cni-t5 && ip link del dev wren-t5 2>/dev/null || true; ip netns del pod-1 2>/dev/null || true; ip netns del pod-2 2>/dev/null || true; ip netns add pod-1 && ip netns add pod-2")
	t.Cleanup(func() {
		_, _ = invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "DEL", "CNI_CONTAINERID": "pod-1", "CNI_NETNS": "/var/run/netns/pod-1", "CNI_IFNAME": "eth0"}, netConf)
		_, _ = invokeCNI(t, cfg.vmName, map[string]string{"CNI_COMMAND": "DEL", "CNI_CONTAINERID": "pod-2", "CNI_NETNS": "/var/run/netns/pod-2", "CNI_IFNAME": "eth0"}, netConf)
		_, _ = limaExec(t, cfg.vmName, "ip netns del pod-1 2>/dev/null || true; ip netns del pod-2 2>/dev/null || true; ip link del dev wren-t5 2>/dev/null || true; rm -rf /tmp/wren-cni-t5")
	})

	out1, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-1",
		"CNI_NETNS":       "/var/run/netns/pod-1",
		"CNI_IFNAME":      "eth0",
	}, netConf)
	if err != nil {
		t.Fatalf("ADD pod-1 failed: %v\n%s", err, out1)
	}
	var res1 cniAddResp
	if err := json.Unmarshal([]byte(out1), &res1); err != nil {
		t.Fatalf("parse ADD pod-1: %v", err)
	}
	if len(res1.IPs) != 1 || res1.IPs[0].Address != "10.244.12.2/30" {
		t.Fatalf("expected 10.244.12.2/30 for pod-1, got %+v", res1.IPs)
	}

	// Second concurrent pod must fail because /30 is full.
	if out2, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-2",
		"CNI_NETNS":       "/var/run/netns/pod-2",
		"CNI_IFNAME":      "eth0",
	}, netConf); err == nil {
		t.Fatalf("expected ADD pod-2 on exhausted /30 to fail, got success:\n%s", out2)
	}

	// DEL pod-1 twice (idempotency).
	for i := 1; i <= 2; i++ {
		if delOut, err := invokeCNI(t, cfg.vmName, map[string]string{
			"CNI_COMMAND":     "DEL",
			"CNI_CONTAINERID": "pod-1",
			"CNI_NETNS":       "/var/run/netns/pod-1",
			"CNI_IFNAME":      "eth0",
		}, netConf); err != nil {
			t.Fatalf("DEL pod-1 attempt %d failed: %v\n%s", i, err, delOut)
		}
	}

	// Now pod-2 must succeed and reuse 10.244.12.2/30.
	out2, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-2",
		"CNI_NETNS":       "/var/run/netns/pod-2",
		"CNI_IFNAME":      "eth0",
	}, netConf)
	if err != nil {
		t.Fatalf("ADD pod-2 after DEL pod-1 failed: %v\n%s", err, out2)
	}
	var res2 cniAddResp
	if err := json.Unmarshal([]byte(out2), &res2); err != nil {
		t.Fatalf("parse ADD pod-2: %v", err)
	}
	if len(res2.IPs) != 1 || res2.IPs[0].Address != "10.244.12.2/30" {
		t.Fatalf("expected reused 10.244.12.2/30 for pod-2, got %+v", res2.IPs)
	}
}

func Test06_CleanTeardownNoLeakedVeths(t *testing.T) {
	cfg := ensureDeployedPlugin(t)
	netConf := `{"cniVersion":"1.0.0","name":"wren-t6","type":"wren-cni","bridge":"wren-t6","subnet":"10.244.13.0/24","dataDir":"/tmp/wren-cni-t6"}`

	limaExecMust(t, cfg.vmName, "rm -rf /tmp/wren-cni-t6 && ip link del dev wren-t6 2>/dev/null || true; ip netns del pod-clean 2>/dev/null || true; ip netns add pod-clean")
	t.Cleanup(func() {
		_, _ = limaExec(t, cfg.vmName, "ip netns del pod-clean 2>/dev/null || true; ip link del dev wren-t6 2>/dev/null || true; rm -rf /tmp/wren-cni-t6")
	})

	if out, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "ADD",
		"CNI_CONTAINERID": "pod-clean",
		"CNI_NETNS":       "/var/run/netns/pod-clean",
		"CNI_IFNAME":      "eth0",
	}, netConf); err != nil {
		t.Fatalf("ADD pod-clean failed: %v\n%s", err, out)
	}

	// Delete the netns BEFORE calling DEL to verify DEL still cleans up host veth + IPAM without error.
	limaExecMust(t, cfg.vmName, "ip netns del pod-clean")

	if out, err := invokeCNI(t, cfg.vmName, map[string]string{
		"CNI_COMMAND":     "DEL",
		"CNI_CONTAINERID": "pod-clean",
		"CNI_NETNS":       "/var/run/netns/pod-clean",
		"CNI_IFNAME":      "eth0",
	}, netConf); err != nil {
		t.Fatalf("DEL after netns deletion failed: %v\n%s", err, out)
	}

	attached := limaExecMust(t, cfg.vmName, "ip -o link show master wren-t6 || true")
	if attached != "" {
		t.Fatalf("expected zero veths left attached to wren-t6, got:\n%s", attached)
	}
}

// Command wren-cni implements a Linux CNI v1.0.0 bridge network plugin.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"strings"

	"dayzero.local/pod-network-by-hand/internal/ipam"
)

const cniVersion = "1.0.0"

type netConf struct {
	CNIVersion string `json:"cniVersion"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Bridge     string `json:"bridge"`
	Subnet     string `json:"subnet"`
	DataDir    string `json:"dataDir"`
}

type versionResult struct {
	CNIVersion        string   `json:"cniVersion"`
	SupportedVersions []string `json:"supportedVersions"`
}

type cniInterface struct {
	Name    string `json:"name"`
	Sandbox string `json:"sandbox,omitempty"`
}

type cniIP struct {
	Interface int    `json:"interface"`
	Address   string `json:"address"`
	Gateway   string `json:"gateway,omitempty"`
}

type cniRoute struct {
	Dst string `json:"dst"`
	GW  string `json:"gw,omitempty"`
}

type addResult struct {
	CNIVersion string         `json:"cniVersion"`
	Interfaces []cniInterface `json:"interfaces"`
	IPs        []cniIP        `json:"ips"`
	Routes     []cniRoute     `json:"routes"`
}

type cniError struct {
	CNIVersion string `json:"cniVersion"`
	Code       int    `json:"code"`
	Msg        string `json:"msg"`
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func fail(w io.Writer, code int, msg string) int {
	writeJSON(w, cniError{
		CNIVersion: cniVersion,
		Code:       code,
		Msg:        msg,
	})
	return 1
}

func parseConf(r io.Reader) (netConf, error) {
	var conf netConf
	raw, err := io.ReadAll(r)
	if err != nil {
		return conf, fmt.Errorf("read stdin config: %w", err)
	}
	if err := json.Unmarshal(raw, &conf); err != nil {
		return conf, fmt.Errorf("parse stdin JSON config: %w", err)
	}
	if conf.Name == "" {
		return conf, errors.New("config field 'name' is required")
	}
	if conf.Subnet == "" {
		return conf, errors.New("config field 'subnet' is required")
	}
	if conf.Bridge == "" {
		conf.Bridge = "wren0"
	}
	if conf.DataDir == "" {
		conf.DataDir = "/var/lib/wren-cni"
	}
	return conf, nil
}

func hostVethName(containerID, ifName string) string {
	sum := sha256.Sum256([]byte(containerID + ":" + ifName))
	return "veth-" + hex.EncodeToString(sum[:])[:8]
}

func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w (%s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func ensureBridge(bridge string, gwCIDR string) error {
	if _, err := runCmd("ip", "link", "show", "dev", bridge); err != nil {
		if _, err := runCmd("ip", "link", "add", "name", bridge, "type", "bridge"); err != nil {
			return err
		}
	}
	if _, err := runCmd("ip", "addr", "replace", gwCIDR, "dev", bridge); err != nil {
		return err
	}
	if _, err := runCmd("ip", "link", "set", "dev", bridge, "up"); err != nil {
		return err
	}
	return nil
}

func cmdAdd(conf netConf, containerID, netns, ifName string, stdout io.Writer) int {
	if containerID == "" || netns == "" || ifName == "" {
		return fail(stdout, 4, "CNI_CONTAINERID, CNI_NETNS, and CNI_IFNAME are required for ADD")
	}
	if _, err := os.Stat(netns); err != nil {
		return fail(stdout, 4, fmt.Sprintf("netns %q not accessible: %v", netns, err))
	}

	store, err := ipam.NewStore(conf.DataDir, conf.Name, conf.Subnet)
	if err != nil {
		return fail(stdout, 4, err.Error())
	}

	bits := store.Prefix().Bits()
	gw := store.Gateway()
	gwCIDR := fmt.Sprintf("%s/%d", gw.String(), bits)

	if err := ensureBridge(conf.Bridge, gwCIDR); err != nil {
		return fail(stdout, 11, fmt.Sprintf("setup bridge %s: %v", conf.Bridge, err))
	}

	podIP, err := store.Allocate(containerID)
	if err != nil {
		return fail(stdout, 11, fmt.Sprintf("allocate IP: %v", err))
	}
	podCIDR := fmt.Sprintf("%s/%d", podIP.String(), bits)

	hostVeth := hostVethName(containerID, ifName)
	peerTemp := "p-" + hostVeth[5:]

	rollback := func() {
		_, _ = runCmd("ip", "link", "del", "dev", hostVeth)
		_ = store.Release(containerID)
	}

	// Clean up any stale veth from a previous failed attempt for the same container.
	_, _ = runCmd("ip", "link", "del", "dev", hostVeth)

	if _, err := runCmd("ip", "link", "add", hostVeth, "type", "veth", "peer", "name", peerTemp); err != nil {
		rollback()
		return fail(stdout, 11, fmt.Sprintf("create veth pair: %v", err))
	}
	if _, err := runCmd("ip", "link", "set", "dev", hostVeth, "master", conf.Bridge); err != nil {
		rollback()
		return fail(stdout, 11, fmt.Sprintf("attach %s to %s: %v", hostVeth, conf.Bridge, err))
	}
	if _, err := runCmd("ip", "link", "set", "dev", hostVeth, "up"); err != nil {
		rollback()
		return fail(stdout, 11, fmt.Sprintf("bring up %s: %v", hostVeth, err))
	}
	if _, err := runCmd("ip", "link", "set", "dev", peerTemp, "netns", netns); err != nil {
		rollback()
		return fail(stdout, 11, fmt.Sprintf("move %s into netns %s: %v", peerTemp, netns, err))
	}

	nsSteps := [][]string{
		{"--net=" + netns, "ip", "link", "set", "dev", "lo", "up"},
		{"--net=" + netns, "ip", "link", "set", "dev", peerTemp, "name", ifName},
		{"--net=" + netns, "ip", "addr", "replace", podCIDR, "dev", ifName},
		{"--net=" + netns, "ip", "link", "set", "dev", ifName, "up"},
		{"--net=" + netns, "ip", "route", "replace", "default", "via", gw.String(), "dev", ifName},
	}
	for _, step := range nsSteps {
		if _, err := runCmd("nsenter", step...); err != nil {
			rollback()
			return fail(stdout, 11, fmt.Sprintf("configure netns interface: %v", err))
		}
	}

	res := addResult{
		CNIVersion: cniVersion,
		Interfaces: []cniInterface{
			{Name: conf.Bridge},
			{Name: hostVeth},
			{Name: ifName, Sandbox: netns},
		},
		IPs: []cniIP{
			{Interface: 2, Address: podCIDR, Gateway: gw.String()},
		},
		Routes: []cniRoute{
			{Dst: "0.0.0.0/0", GW: gw.String()},
		},
	}
	writeJSON(stdout, res)
	return 0
}

func cmdCheck(conf netConf, containerID, netns, ifName string, stdout io.Writer) int {
	if containerID == "" || netns == "" || ifName == "" {
		return fail(stdout, 4, "CNI_CONTAINERID, CNI_NETNS, and CNI_IFNAME are required for CHECK")
	}
	store, err := ipam.NewStore(conf.DataDir, conf.Name, conf.Subnet)
	if err != nil {
		return fail(stdout, 4, err.Error())
	}

	out, err := runCmd("ip", "link", "show", "dev", conf.Bridge)
	if err != nil || !strings.Contains(out, "UP") {
		return fail(stdout, 11, fmt.Sprintf("bridge %s is missing or down", conf.Bridge))
	}

	wantIP, ok, err := store.Lookup(containerID)
	if err != nil || !ok {
		return fail(stdout, 11, fmt.Sprintf("no IPAM allocation found for container %s", containerID))
	}

	linkOut, err := runCmd("nsenter", "--net="+netns, "ip", "link", "show", "dev", ifName)
	if err != nil || !strings.Contains(linkOut, "UP") {
		return fail(stdout, 11, fmt.Sprintf("interface %s in %s is missing or down", ifName, netns))
	}

	addrOut, err := runCmd("nsenter", "--net="+netns, "ip", "-4", "-o", "addr", "show", "dev", ifName)
	wantCIDR := fmt.Sprintf("%s/%d", wantIP.String(), store.Prefix().Bits())
	if err != nil || !strings.Contains(addrOut, wantCIDR) {
		return fail(stdout, 11, fmt.Sprintf("interface %s in %s does not have expected IP %s", ifName, netns, wantCIDR))
	}
	return 0
}

func cmdDel(conf netConf, containerID, netns, ifName string, stdout io.Writer) int {
	if containerID == "" || ifName == "" {
		return fail(stdout, 4, "CNI_CONTAINERID and CNI_IFNAME are required for DEL")
	}
	store, err := ipam.NewStore(conf.DataDir, conf.Name, conf.Subnet)
	if err != nil {
		return fail(stdout, 4, err.Error())
	}

	if netns != "" {
		if _, err := os.Stat(netns); err == nil {
			_, _ = runCmd("nsenter", "--net="+netns, "ip", "link", "del", "dev", ifName)
		}
	}
	hostVeth := hostVethName(containerID, ifName)
	_, _ = runCmd("ip", "link", "del", "dev", hostVeth)

	if err := store.Release(containerID); err != nil {
		return fail(stdout, 11, fmt.Sprintf("release IP: %v", err))
	}
	return 0
}

func run(stdin io.Reader, stdout io.Writer) int {
	command := os.Getenv("CNI_COMMAND")
	switch command {
	case "VERSION":
		writeJSON(stdout, versionResult{
			CNIVersion:        cniVersion,
			SupportedVersions: []string{cniVersion},
		})
		return 0
	case "ADD", "CHECK", "DEL":
		conf, err := parseConf(stdin)
		if err != nil {
			return fail(stdout, 7, err.Error())
		}
		// Keep netip imported for clear subnet validation guarantees.
		if _, err := netip.ParsePrefix(conf.Subnet); err != nil {
			return fail(stdout, 7, fmt.Sprintf("invalid subnet: %v", err))
		}
		containerID := os.Getenv("CNI_CONTAINERID")
		netns := os.Getenv("CNI_NETNS")
		ifName := os.Getenv("CNI_IFNAME")
		switch command {
		case "ADD":
			return cmdAdd(conf, containerID, netns, ifName, stdout)
		case "CHECK":
			return cmdCheck(conf, containerID, netns, ifName, stdout)
		default:
			return cmdDel(conf, containerID, netns, ifName, stdout)
		}
	default:
		return fail(stdout, 4, fmt.Sprintf("unsupported or missing CNI_COMMAND %q", command))
	}
}

func main() {
	os.Exit(run(os.Stdin, os.Stdout))
}

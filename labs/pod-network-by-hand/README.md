# Lab 4: Build a Linux CNI Pod Network Plugin by Hand (`pod-network-by-hand`)

## Situation

Ledger's `phoenix-*` workloads run across Kubernetes nodes where every pod gets its own IP address and network namespace without NAT between pods. Before operating Cilium eBPF datapaths and Cluster Mesh at scale (Labs 25 and 26), Ledger's platform engineers need to understand the exact Linux kernel plumbing that every CNI plugin performs under the hood: network namespaces (`netns`), `veth` pairs, L2 Linux bridges, routing tables, and file-locked IP address management (IPAM).

Your task is to build `wren-cni`, a standalone Linux CNI v1.0.0 plugin in Go that implements `VERSION`, `ADD`, `CHECK`, and `DEL` with file-locked IPAM and wires real Linux network namespaces together over a Linux bridge.

**Environment and simulation disclosure:**
- `make up LAB=pod-network-by-hand` provisions one 2 CPU / 2 GiB Ubuntu 26.04 LTS Lima VM (`dayzero-pod-network-by-hand`, `vmType: vz` on macOS, `qemu` on Linux) with `iproute2`, `iputils-ping`, `util-linux` (`nsenter`), and `net.ipv4.ip_forward=1`.
- Acceptance tests detect the VM's guest architecture (`uname -m`), cross-compile your Go plugin (`GOOS=linux GOARCH=<arch> CGO_ENABLED=0`), copy it into the VM, and exercise real Linux `netns`, `veth`, and `bridge` primitives directly inside the VM. No Kubernetes cluster is required and `~/.kube/config` is never touched.
- **Measured memory:** ~366 MiB active guest RAM (via `free -m`) inside 2 GiB allocated for the single Lima `vz` VM, measured on Apple Silicon macOS (`arm64`, Lima `v2.3.1`); `lab.yaml` budgets `ram_gb: 2`.

## Build

Implement `wren-cni` inside `work/pod-network-by-hand` (Go module `dayzero.local/pod-network-by-hand`, binary package `./cmd/wren-cni`).

### CNI v1.0.0 Environment and Stdin Contract

Read standard CNI environment variables:

- `CNI_COMMAND`: `VERSION`, `ADD`, `CHECK`, or `DEL`
- `CNI_CONTAINERID`: unique container identifier
- `CNI_NETNS`: path to the target Linux network namespace (for example `/var/run/netns/pod-a`)
- `CNI_IFNAME`: interface name inside the container network namespace (for example `eth0`)

For `ADD`, `CHECK`, and `DEL`, parse JSON network configuration from `stdin`:

```json
{
  "cniVersion": "1.0.0",
  "name": "wren-net",
  "type": "wren-cni",
  "bridge": "wren0",
  "subnet": "10.244.0.0/24",
  "dataDir": "/var/lib/wren-cni"
}
```

Defaults when omitted: `bridge: "wren0"`, `dataDir: "/var/lib/wren-cni"`.

### Command Behaviour

1. **`VERSION`**: print valid CNI v1.0.0 JSON (`{"cniVersion":"1.0.0","supportedVersions":["1.0.0"]}`) to `stdout` and exit `0`.
2. **`ADD`**:
   - Validate `CNI_CONTAINERID`, `CNI_NETNS`, `CNI_IFNAME`, and IPv4 `subnet` (prefix length `<= 30`).
   - Create/configure Linux bridge `<bridge>` in the host namespace with the gateway IP (first usable host IP in `subnet`, for example `.1`) and bring it `UP`.
   - Allocate a unique IPv4 address from `subnet` (excluding network address, gateway, and broadcast) using file-locked persistent IPAM state under `<dataDir>`. Return an error if the subnet is exhausted.
   - Create a `veth` pair, attach the host side to `<bridge>` and bring it `UP`, move the peer into `CNI_NETNS`, rename it to `CNI_IFNAME`, bring up `lo` and `CNI_IFNAME`, assign `<ip>/<prefixLen>`, and add the default route via the gateway IP.
   - Print a valid CNI v1.0.0 Result JSON (`cniVersion`, `interfaces`, `ips`, `routes`) to `stdout` and exit `0`.
3. **`CHECK`**:
   - Verify `<bridge>` exists and is `UP`, `CNI_CONTAINERID` has an IPAM allocation, and `CNI_IFNAME` inside `CNI_NETNS` is `UP` with the expected IPv4 CIDR.
   - Exit `0` when healthy; exit non-zero with CNI error JSON if missing or drifted.
4. **`DEL`**:
   - Must be idempotent: succeed (`exit 0`) even if called twice or if `CNI_NETNS` has already been deleted.
   - Remove the container interface / host `veth` if present and release `CNI_CONTAINERID`'s IPAM allocation so subsequent `ADD` calls can reuse it.
5. **Errors**: on any failure, print CNI v1.0.0 error JSON (`{"cniVersion":"1.0.0","code":<non-zero>,"msg":"..."}`) to `stdout` and exit non-zero.

## Acceptance Criteria

Run `make check LAB=pod-network-by-hand` to execute the black-box acceptance suite in `labs/pod-network-by-hand/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_BuildAndRaceClean`: `go test -race -count=1 ./...` passes in your workspace and `./cmd/wren-cni` cross-compiles cleanly with `GOOS=linux GOARCH=<guest-arch> CGO_ENABLED=0`.
2. `Test02_CNIVersionAndInvalidInput`: `CNI_COMMAND=VERSION` prints valid CNI v1.0.0 version JSON, and invalid `ADD` invocations (missing `CNI_NETNS`) exit non-zero with valid CNI error JSON.
3. `Test03_AddCheckAndPodToPodConnectivity`: `ADD` wires two real Linux network namespaces (`pod-a`, `pod-b`) to `wren0`, `CHECK` succeeds on both, and bidirectional ICMP `ping` works between `pod-a`, `pod-b`, and the bridge gateway.
4. `Test04_CheckDetectsDrift`: Deleting `eth0` inside a running pod namespace causes `CNI_COMMAND=CHECK` to fail cleanly.
5. `Test05_DelIdempotentAndIPAMReuse`: On a `/30` subnet (one usable pod IP), a second concurrent `ADD` fails with exhaustion, calling `DEL` twice succeeds idempotently, and a subsequent `ADD` reuses the released IP.
6. `Test06_CleanTeardownNoLeakedVeths`: Deleting the netns before calling `DEL` still succeeds cleanly and leaves zero `veth` interfaces attached to the bridge.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: CNI Contract, JSON Config, and File-Locked IPAM (60-90 min)
- Parse CNI env vars and stdin JSON, implement `VERSION` and CNI error JSON formatting.
- Build a file-locked (`flock`) IPAM store with unit tests covering allocation, idempotency, exhaustion on `/30`, and release/reuse.
- Verify with `make check LAB=pod-network-by-hand TEST='Test01|Test02'`.

### Milestone 2: Linux Bridge, `veth` Pairs, and `ADD` Connectivity (60-90 min)
- Implement `ADD` to create/configure the Linux bridge, create a `veth` pair, move the peer into `CNI_NETNS`, assign IP + default route, and print CNI v1.0.0 Result JSON.
- Verify with `make check LAB=pod-network-by-hand TEST='Test03'`.

### Milestone 3: `CHECK` Drift Detection and Idempotent `DEL` (60-90 min)
- Implement `CHECK` to verify bridge state, IPAM record, and in-netns interface/IP state.
- Implement idempotent `DEL` (handling already-deleted netns and repeated calls) with host `veth` cleanup and IPAM release.
- Verify the full suite with `make check LAB=pod-network-by-hand`.

## Break It

After all acceptance tests pass, inject these two failures inside the Lima VM (`dayzero-pod-network-by-hand`) and record what you observe in `work/pod-network-by-hand/NOTES.md`:

1. **Exhaust a `/30` subnet and recover:**
   Create two namespaces (`ip netns add break-a && ip netns add break-b`) inside the VM and run `wren-cni` `ADD` for `break-a` on `10.244.99.0/30` (`bridge: wren-break`). Attempt `ADD` for `break-b` and observe the CNI JSON subnet exhaustion error. Run `DEL` for `break-a` twice (confirming idempotency), then run `ADD` for `break-b` and confirm it receives `10.244.99.2/30`. Clean up both namespaces and `wren-break` afterward.
2. **Break pod connectivity and detect it with `CHECK`:**
   With `break-b` connected, run `ip netns exec break-b ip link set dev eth0 down` (or delete `eth0`), confirm `ip netns exec break-b ping -c 1 -W 1 10.244.99.1` fails, and run `CNI_COMMAND=CHECK` to verify `wren-cni` reports a non-zero CNI error JSON. Clean up with `DEL` and `ip netns del break-b`.

## Explain It

Record concise written answers in `work/pod-network-by-hand/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why this design?** Why does CNI invoke a short-lived binary per pod event with env vars + stdin JSON rather than requiring every runtime to link a Go library?
2. **Idempotency and crash recovery:** Why does the CNI specification mandate that `DEL` succeed even when the netns is already gone or `DEL` is called multiple times?
3. **What breaks at multi-node scale?** Our `wren-cni` connects pods on a single node via a Linux bridge. What breaks when `phoenix-api` on Node A must talk to `phoenix-payments` on Node B, and how do overlay (VXLAN/Geneve) vs native routing (BGP) CNIs solve it?
4. **Rollback and blast radius:** If a bad CNI plugin binary is rolled out to a production Kubernetes node, what happens to existing running pods vs newly scheduled pods, and how do you roll back safely?
5. **Conntrack and NAT limits:** Where do Linux bridge + iptables CNIs hit performance cliffs at 10,000+ Kubernetes Services?

### Go Engineering Questions
6. **Why Go fits CNI plugins:** Why are most Kubernetes CNI plugins (and `containerd`/`kubelet`) written in Go with static `CGO_ENABLED=0` binaries?
7. **When not to use Go:** Where does Go stop and C/Rust/eBPF take over inside a modern datapath like Cilium?

### Predict, Try, Explain (`cca`, `cnpe`)

Work through all three prompts against your running Lima VM before reading any reference notes (reference explanations and official CNI/Cilium documentation links live in `labs/pod-network-by-hand/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **CNI IPAM and subnet boundaries (`cca/architecture/role-in-kubernetes`, `cca/architecture/ipam`):**
   - *Predict:* In a `/30` subnet (`10.244.99.0/30`), how many pods can be attached simultaneously, and what happens if `DEL` fails to release an IP when a pod's netns disappears first?
   - *Try:* Run Break It step 1 and inspect the JSON file inside `/tmp/wren-break-ipam` before and after `DEL`.
   - *Explain:* How does Cilium's Cluster Pool IPAM avoid per-node manual subnet allocation and file-lock bottlenecks?

2. **L2 bridge vs L3 routing (`cca/architecture/datapath-models`, `cnpe/architecture-infra/networking-storage-compute`):**
   - *Predict:* When `pod-a` pings `pod-b` on the same bridge `wren0`, does the packet get routed by the host's IP routing table or switched at Layer 2 by `wren0`?
   - *Try:* With `pod-a` and `pod-b` active, inspect `bridge fdb show br wren0` and `ip netns exec pod-a ip neigh` inside the VM after pinging.
   - *Explain:* How do Cilium's encapsulation (VXLAN/Geneve) and native routing datapath models extend pod-to-pod connectivity across multiple nodes?

3. **eBPF vs iptables (`cca/ebpf/role-in-cilium`, `cca/ebpf/ebpf-vs-iptables`):**
   - *Predict:* Why does `kube-proxy` in iptables mode degrade as Services grow into the thousands, and how does Cilium's eBPF datapath achieve `O(1)` service lookup?
   - *Try:* Inspect `iptables -t nat -L -n` inside the VM to see how linear chains are structured, and trace the hops a packet takes through `pod-a -> veth -> wren0 -> veth -> pod-b`.
   - *Explain:* Which Linux kernel hooks (`tc`, `cgroup` socket hooks) does Cilium attach eBPF programs to, and what does bypassing the host bridge and iptables save per packet?

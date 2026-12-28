# Lab 3: Build a Three-Node HA Kubernetes Control Plane From Scratch (`cluster-from-scratch`)

## Situation

Ledger runs regional production Kubernetes clusters (`ledger-us-east`, `ledger-eu-west`, `ledger-ap-south`) for its core payment services (`phoenix-api`, `phoenix-checkout`, `phoenix-payments`, `phoenix-ledger`). When a control-plane outage or certificate expiry happens at 03:00, platform engineers cannot treat `kubeadm` or a managed control plane as a black box; they need first-hand mastery of how PKI, etcd Raft quorum, `kube-apiserver` encryption at rest, leader-elected controllers, and `kubelet` wire together.

Your task is to bootstrap a working three-node HA Kubernetes `v1.37.4` control plane completely from scratch (no `kubeadm`, no `k3s`, no `kind`) across three Ubuntu 26.04 LTS Lima VMs (`cp1`, `cp2`, `cp3`).

**Environment and simulation disclosure:**
- `make up LAB=cluster-from-scratch` provisions three 2 CPU / 2 GiB Ubuntu 26.04 LTS Lima VMs (`dayzero-cluster-from-scratch-cp1`, `-cp2`, `-cp3`) using rootless `user-v2` networking (`vmType: vz` on macOS, `qemu` on Linux) with Kubernetes `v1.37.4`, `etcd v3.5.21`, CNI plugins `v1.6.2`, and `containerd` pre-installed as raw, unconfigured binaries.
- To stay within a 16 GB laptop budget, all three control-plane nodes run untainted so workloads schedule directly onto `cp1`, `cp2`, and `cp3` without a fourth worker VM. On 16 GB macOS laptops, stop Docker Desktop before running this Lima-only lab.
- `cp1:6443` is forwarded to a dynamically allocated host loopback port recorded in `.state/cluster-from-scratch/nodes.env` (`API_PORT`). `~/.kube/config` is never read or modified.
- **Measured memory:** ~2.19 GiB active guest RAM across the three VMs (`768 MiB` on `cp1`, `769 MiB` on `cp2`, `710 MiB` on `cp3`, `2,247 MiB` total via `free -m`) inside 6 GiB allocated (`3 x 2 GiB` Lima `vz` VMs), measured on Apple Silicon macOS (`arm64`, Lima `v2.3.1`); `lab.yaml` budgets `ram_gb: 7` for headroom.

## Build

Implement your bootstrap automation inside `work/cluster-from-scratch/bootstrap.sh` (or run your steps manually and capture them in `bootstrap.sh`), reading VM names, `lima0` IPs, and `API_PORT` from `${DAYZERO_STATE_DIR}/nodes.env` (default `.state/cluster-from-scratch/nodes.env`).

### 1. Public Key Infrastructure (PKI) and Encryption at Rest

Generate all certificates and keys with `openssl` (no `kubeadm`):

- Separate **Cluster CA** (`/etc/kubernetes/pki/ca.crt`, `ca.key`) and **etcd CA** (`/etc/kubernetes/pki/etcd-ca.crt`, `etcd-ca.key`).
- Service account signing keypair (`/etc/kubernetes/pki/sa.key`, `sa.pub`).
- `kube-apiserver` server certificate (`/etc/kubernetes/pki/apiserver.crt`, `.key`) signed by the Cluster CA with SANs covering `127.0.0.1`, `10.96.0.1`, `CP1_IP`, `CP2_IP`, `CP3_IP`, `localhost`, `cp1`, `cp2`, `cp3`, `kubernetes`, `kubernetes.default`, `kubernetes.default.svc`, and `kubernetes.default.svc.cluster.local`.
- Client certificates for `admin` (`O=system:masters`), `kube-apiserver-kubelet-client` (`O=system:masters`), `system:kube-controller-manager`, `system:kube-scheduler`, `system:kube-proxy`, and per-node `kubelet` (`CN=system:node:cp1..3`, `O=system:nodes`).
- etcd peer/server certificates on each node (`/etc/kubernetes/pki/etcd.crt`, `.key`) and `/etc/kubernetes/pki/apiserver-etcd-client.crt` (`.key`) signed by the etcd CA.
- `EncryptionConfiguration` (`/etc/kubernetes/pki/encryption-config.yaml`) encrypting `secrets` using `aescbc` (32-byte random key) first, with `identity: {}` fallback.

### 2. Three-Node TLS etcd Cluster

Configure and run `etcd.service` on `cp1`, `cp2`, and `cp3` forming one 3-member Raft cluster (`cp1`, `cp2`, `cp3`) over `https://<node-ip>:2379` (client) and `https://<node-ip>:2380` (peer) with `--client-cert-auth=true` and `--peer-client-cert-auth=true`.

### 3. HA Control Plane Components

Run systemd services on all three VMs:

- `kube-apiserver.service`: connected to all three etcd endpoints over TLS, `--anonymous-auth=false`, `--authorization-mode=Node,RBAC`, `--enable-admission-plugins=NodeRestriction`, `--encryption-provider-config=/etc/kubernetes/pki/encryption-config.yaml`, `--service-cluster-ip-range=10.96.0.0/16`, listening on `:6443`.
- `kube-controller-manager.service`: `--leader-elect=true`, `--allocate-node-cidrs=true`, `--cluster-cidr=10.244.0.0/16`, `--use-service-account-credentials=true`.
- `kube-scheduler.service`: `--leader-elect=true`.
- Apply `system:kube-apiserver-to-kubelet` ClusterRole and ClusterRoleBinding so `kube-apiserver` can proxy/logs/exec to kubelets.

### 4. Untainted Node Data Plane and Isolated Admin Kubeconfig

On all three VMs:

- Configure CNI bridge networking (`/etc/cni/net.d/10-bridge.conf` with pod CIDRs `10.244.1.0/24`, `10.244.2.0/24`, `10.244.3.0/24` and `/etc/cni/net.d/99-loopback.conf`) and static inter-node pod subnet routes over `lima0`.
- Run `kubelet.service` (`cgroupDriver: systemd`, `containerd` CRI, webhook authz, no `NoSchedule` taints) and `kube-proxy.service`.
- Write the admin kubeconfig (`0600`) to `${DAYZERO_KUBECONFIG}` (`.state/cluster-from-scratch/kubeconfig`) pointing to `https://127.0.0.1:${API_PORT}`. Never touch `~/.kube/config`.

## Acceptance Criteria

Run `make check LAB=cluster-from-scratch` to execute the black-box acceptance suite in `labs/cluster-from-scratch/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_ThreeNodeEtcdQuorum`: `etcdctl endpoint health` and `etcdctl member list` over TLS report all three members (`cp1`, `cp2`, `cp3`) healthy.
2. `Test02_ThreeAPIServersAndPKI`: `${DAYZERO_KUBECONFIG}` is isolated from `~/.kube`, `/readyz` returns `ok` on all three API servers (`cp1`, `cp2`, `cp3`) using the cluster CA, and anonymous requests to `/api/v1/namespaces` are rejected (`401`/`403`).
3. `Test03_ControllerManagerAndSchedulerHA`: `kube-controller-manager` and `kube-scheduler` are `active` on all three VMs and hold `coordination.k8s.io/v1` `Lease` objects in `kube-system`.
4. `Test04_UntaintedNodesAndPodScheduling`: All three nodes (`cp1`, `cp2`, `cp3`) are `Ready=True` with zero `NoSchedule` taints, and a real `pause` Pod schedules and reaches `Running` + `Ready=True`.
5. `Test05_EncryptionAtRestInEtcd`: Creating a Kubernetes `Secret` stores an `aescbc`-encrypted payload in etcd starting with `k8s:enc:aescbc:v1:` with zero plaintext leakage.
6. `Test06_ControlPlaneFailoverTolerance`: Stopping `etcd` and `kube-apiserver` on `cp3` leaves the cluster able to create and read a `ConfigMap` on 2/3 quorum, and restarting `cp3` restores 3/3 etcd and API server health.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: PKI Hierarchy, Kubeconfigs, and Encryption Configuration (60-90 min)
- Source `.state/cluster-from-scratch/nodes.env` and generate separate Cluster CA and etcd CA, all server/client certs with required SANs, `sa.key`/`sa.pub`, and `encryption-config.yaml`.
- Generate component kubeconfigs and `${DAYZERO_KUBECONFIG}` (`0600`) pointing to `https://127.0.0.1:${API_PORT}`.

### Milestone 2: Three-Node TLS etcd Cluster (60-90 min)
- Distribute etcd PKI and `etcd.service` to `cp1`, `cp2`, and `cp3`, start all three members, and verify 3/3 Raft health.
- Verify with `make check LAB=cluster-from-scratch TEST='Test01'`.

### Milestone 3: Three-Node Control Plane (`apiserver`, `controller-manager`, `scheduler`) (60-90 min)
- Distribute `kube-apiserver`, `kube-controller-manager`, and `kube-scheduler` units across all three VMs and apply `system:kube-apiserver-to-kubelet` RBAC.
- Verify with `make check LAB=cluster-from-scratch TEST='Test01|Test02|Test03|Test05'`.

### Milestone 4: Untainted Kubelets, CNI Bridge, and HA Failover (60-90 min)
- Configure CNI bridge + static pod CIDR routes, `kubelet.service`, and `kube-proxy.service` on all three VMs.
- Verify all 3 nodes become `Ready` and pass the full suite with `make check LAB=cluster-from-scratch`.

## Break It

After all acceptance tests pass, inject these two failures against your cluster and record what you observe in `work/cluster-from-scratch/NOTES.md`:

1. **Lose quorum (2 of 3 etcd members down) and recover:**
   Stop `etcd` on `cp2` and `cp3` (`limactl shell dayzero-cluster-from-scratch-cp2 -- sudo systemctl stop etcd` and `limactl shell dayzero-cluster-from-scratch-cp3 -- sudo systemctl stop etcd`). Try creating a ConfigMap with `kubectl --kubeconfig .state/cluster-from-scratch/kubeconfig create cm quorum-lost --from-literal=a=b --request-timeout=5s` and observe the timeout/unavailable error. Restart `etcd` on `cp2` (`sudo systemctl start etcd`), confirm writes succeed immediately on 2/3 quorum, then restart `etcd` on `cp3` and delete `cm/quorum-lost`.
2. **Inspect raw encrypted vs decrypted Secret storage:**
   Create a Secret (`kubectl --kubeconfig .state/cluster-from-scratch/kubeconfig create secret generic phoenix-audit --from-literal=api_key=ledger-secret-99`), read `/registry/secrets/default/phoenix-audit` from etcd on `cp1` using `etcdctl get` (confirming `k8s:enc:aescbc:v1:` and no `ledger-secret-99` plaintext), then read it back via `kubectl --kubeconfig .state/cluster-from-scratch/kubeconfig get secret phoenix-audit -o jsonpath='{.data.api_key}' | base64 -d` to confirm transparent decryption. Delete `secret/phoenix-audit` afterward.

## Explain It

Record concise written answers in `work/cluster-from-scratch/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **Why 3 nodes and not 2 or 4?** Explain Raft quorum math (`floor(N/2) + 1`) and why Ledger runs 3 or 5 control-plane nodes in production rather than 2 or 4.
2. **Stacked vs external etcd:** What are the trade-offs between stacked etcd (used here) and a dedicated external etcd cluster?
3. **Zero-downtime certificate rotation:** How do you rotate a soon-to-expire `kube-apiserver` certificate and the root Cluster CA across a live 3-node control plane without dropping traffic?
4. **Encryption key rotation and blast radius:** What happens if `/etc/kubernetes/pki/encryption-config.yaml` is lost, and how do you rotate the `aescbc` key cleanly across all three API servers?
5. **What breaks at 10x scale?** If Ledger scales this cluster to 1,000 worker nodes and 50,000 pods, what fails first in this setup (static routes, single-node `cp1` API port forward, etcd disk IOPS, `aescbc` static keys, untainted control-plane nodes) and how do you redesign each?

### Predict, Try, Explain (`cnpa`, `cnpe`)

Work through all three prompts against your live 3-node cluster before reading any reference notes (reference explanations and official Kubernetes/etcd documentation links live in `labs/cluster-from-scratch/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Etcd quorum loss (`cnpe/observability-ops/incident-diagnosis-remediation`):**
   - *Predict:* With `cp3` stopped (2/3 members up), do `kubectl create` and `kubectl get` succeed? With both `cp2` and `cp3` stopped (1/3 up), what happens to writes and linearizable reads?
   - *Try:* Execute Break It step 1 and observe `etcdctl endpoint health` and `kubectl create cm` at 3/3, 2/3, and 1/3 members.
   - *Explain:* Why does Raft require a strict majority for both writes and linearizable reads?

2. **Secrets encryption at rest (`cnpa/observability-security/k8s-security-essentials`):**
   - *Predict:* Why is Kubernetes' default base64 encoding of Secret fields not encryption, and what prefix appears in etcd when `aescbc` is configured first in `EncryptionConfiguration`?
   - *Try:* Execute Break It step 2 and inspect the raw etcd value alongside `kubectl get secret`.
   - *Explain:* Why does `EncryptionConfiguration` keep `identity: {}` after `aescbc`, and when is it safe to remove `identity: {}`?

3. **Separate CAs and untainted control-plane nodes (`cnpa/core-fundamentals/app-environments-and-infra`, `cnpe/architecture-infra/networking-storage-compute`):**
   - *Predict:* What happens if you try to query `etcd` on port `2379` using the Kubernetes `admin.crt` signed by `ca.crt` instead of `apiserver-etcd-client.crt` signed by `etcd-ca.crt`?
   - *Try:* Run `limactl shell dayzero-cluster-from-scratch-cp1 -- sudo ETCDCTL_API=3 /usr/local/bin/etcdctl --endpoints=https://127.0.0.1:2379 --cacert=/etc/kubernetes/pki/etcd-ca.crt --cert=/etc/kubernetes/pki/apiserver-kubelet-client.crt --key=/etc/kubernetes/pki/apiserver-kubelet-client.key endpoint health` and observe the TLS error.
   - *Explain:* Why do production clusters separate the etcd CA from the Kubernetes CA, and why do production control-plane nodes carry `node-role.kubernetes.io/control-plane:NoSchedule`?

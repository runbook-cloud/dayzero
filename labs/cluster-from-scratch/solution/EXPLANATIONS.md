# Reference Explanations: HA Control Plane, etcd Quorum, PKI, and Encryption at Rest

This file answers the **Predict, try, explain** prompts from `labs/cluster-from-scratch/README.md`.

## 1. Raft Quorum in a 3-Node etcd Cluster (`cnpe/observability-ops/incident-diagnosis-remediation`)

### Why 3 nodes survive 1 failure (and why 2 nodes are worse than 1)
- etcd uses the Raft consensus protocol, where a quorum is strictly more than half of the voting members: `floor(N/2) + 1`.
- For `N = 3`, quorum is `2`:
  - Stopping `cp3` leaves 2/3 members (`cp1`, `cp2`), which still meet quorum. Reads and writes through `kube-apiserver` continue normally.
  - Stopping both `cp2` and `cp3` leaves 1/3 members, which is below quorum (`2`). The remaining etcd member refuses writes and linearizable reads, so `kube-apiserver` returns timeout/unavailable errors until at least one stopped member rejoins.
- A 2-node cluster has quorum `floor(2/2) + 1 = 2`, meaning **zero** fault tolerance (losing either node loses quorum) while doubling the chance of a node failure compared to 1 node. Always run odd-sized etcd clusters (3 or 5).

### Official documentation
- etcd FAQ (optimal cluster size and fault tolerance table): https://etcd.io/docs/v3.5/faq/#what-is-failure-tolerance
- Kubernetes HA topologies (stacked vs external etcd): https://kubernetes.io/docs/setup/production-environment/tools/kubeadm/ha-topology/

## 2. Encryption at Rest for Kubernetes Secrets (`cnpa/observability-security/k8s-security-essentials`)

### Why base64 is not encryption and what `EncryptionConfiguration` changes
- By default, Kubernetes stores `Secret` objects in etcd as plaintext protobuf/JSON (with data fields only base64-encoded, which anyone with etcd read access or an etcd snapshot can decode).
- Passing `--encryption-provider-config=/etc/kubernetes/pki/encryption-config.yaml` with `aescbc` listed first encrypts every newly written `Secret` before persisting it to etcd, prefixing the stored value with `k8s:enc:aescbc:v1:<key-name>:`.
- Listing `identity: {}` second lets `kube-apiserver` still read any older unencrypted secrets created before encryption was enabled, while writing all new or updated secrets with `aescbc`.
- **Key rotation and disaster recovery:** If the `aescbc` key in `encryption-config.yaml` is lost, `kube-apiserver` can no longer decrypt existing Secrets in etcd. To rotate keys safely: add the new key first in `keys`, restart all API servers, run `kubectl get secrets -A -o json | kubectl replace -f -` to re-encrypt every secret under the new key, then remove the old key.

### Official documentation
- Encrypting Confidential Data at Rest: https://kubernetes.io/docs/tasks/administer-cluster/encrypt-data/

## 3. Separate Cluster CA vs etcd CA and Untainted Control-Plane Nodes (`cnpa/core-fundamentals/app-environments-and-infra`, `cnpe/architecture-infra/networking-storage-compute`)

### Why isolate the etcd CA and enforce strict SANs
- Keeping `etcd-ca.crt` separate from the Kubernetes cluster `ca.crt` prevents any client certificate signed by the Kubernetes CA (such as a node kubelet or user cert) from authenticating directly to etcd port `2379`. Only `kube-apiserver` holds `apiserver-etcd-client.crt` signed by `etcd-ca`.
- `kube-apiserver` needs `10.96.0.1` (the `kubernetes.default` Service ClusterIP) in its TLS certificate SANs because in-cluster workloads and controllers reach the API server via `https://10.96.0.1:443`. Missing `10.96.0.1` causes TLS hostname/IP verification failures for pods using in-cluster config.
- On a 16 GB laptop, running 3 untainted 2 GiB control-plane VMs (6 GiB total) lets `kubelet` schedule workloads across all three nodes without needing a fourth worker VM. In production, control-plane nodes normally carry the `node-role.kubernetes.io/control-plane:NoSchedule` taint so noisy application pods cannot starve `etcd` or `kube-apiserver` of CPU, memory, or disk IOPS.

### Official documentation
- Kubernetes PKI Certificates and Requirements: https://kubernetes.io/docs/setup/best-practices/certificates/
- Taints and Tolerations: https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/

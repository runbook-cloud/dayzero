# Reference Explanations: Control-Plane Scaling, Watch Cache, APF, Dashboards, and eBPF vs iptables

This file answers the **Predict, try, explain** prompts from `labs/thousand-nodes/README.md`.

## 1. Quorum `LIST` vs Watch-Cache `LIST` (`cnpa/apis-provisioning/k8s-reconciliation-loop`, `cnpe/architecture-infra/networking-storage-compute`)

### Why `resourceVersion=0` matters at 1,000+ nodes
- A plain `GET /api/v1/nodes` (empty `resourceVersion`) performs a **quorum read** through `etcd` to guarantee linearizable consistency. At 1,000+ nodes (and tens of thousands of pods), frequent quorum `LIST` calls serialize large protobuf payloads out of etcd, spike `kube-apiserver` memory, and starve other control-plane traffic.
- Passing `resourceVersion=0` serves the `LIST` from `kube-apiserver`'s in-memory **watch cache**, avoiding an etcd round-trip. Controllers using `client-go` informers list once and maintain an in-memory cache via long-lived `WATCH` streams, which is why level-triggered informers scale cleanly whereas naive polling loops collapse a cluster.
- **API Priority and Fairness (`PriorityLevelConfiguration` + `FlowSchema`):** Classifies incoming API requests by user/ServiceAccount and resource/verb into isolated concurrency pools (`nominalConcurrencyShares`) with fair queuing, preventing one noisy client (`wren-scale-client`) from exhausting `max-requests-inflight` for `kube-controller-manager` or `kube-scheduler`.

### Official documentation
- Kubernetes API Priority and Fairness: https://kubernetes.io/docs/concepts/cluster-administration/flow-control/
- Kubernetes API Concepts (Efficient detection of changes and `resourceVersion=0`): https://kubernetes.io/docs/reference/using-api/api-concepts/#efficient-detection-of-changes

## 2. Control-Plane Dashboards and SLO Metrics (`pca/alerting-dashboarding/dashboarding-basics`, `cnpe/observability-ops/deployment-metrics-kpis`)

### Why histograms + `histogram_quantile` beat averages
- Control-plane SLOs are defined on tail latency (p99), not mean latency, because a few slow `LIST` calls or `etcd` WAL fsync spikes cause leader-election drops and cascading retries long before averages move.
- `apiserver_request_duration_seconds_bucket` excludes `verb="WATCH"` in latency panels because long-lived watch streams stay open for minutes by design and would distort short-request p99 latency.
- Pairing four complementary signals on one dashboard (API p99 latency, in-flight requests, APF rejections, and `etcd` WAL fsync p99) separates API-layer saturation from underlying etcd disk I/O bottlenecks immediately during an incident.

### Official documentation
- Kubernetes Control Plane Metrics and SLOs: https://kubernetes.io/docs/concepts/cluster-administration/system-metrics/
- Prometheus Histograms and Summaries (`histogram_quantile`): https://prometheus.io/docs/practices/histograms/

## 3. Why `kube-proxy` iptables Degrades at 1,000 Nodes vs eBPF (`cca/ebpf/ebpf-vs-iptables`)

### Linear rule traversal vs `O(1)` hash maps
- KWOK simulates node and pod objects in the control plane without running real `kube-proxy` daemons on 1,000 hosts. On a real 1,000-node cluster running `kube-proxy` in `iptables` mode, every `Service` and `EndpointSlice` update triggers `iptables-restore` on every node, and every new connection traverses linear iptables chains (`O(n)` with Services).
- With eBPF (`Cilium` with `kubeProxyReplacement=true`, practiced in Lab 25), service endpoints are stored in kernel BPF hash maps (`O(1)` lookup) and updated incrementally per key without rewriting an entire rule table.

### Official documentation
- Cilium Kube-Proxy Replacement (eBPF vs iptables): https://docs.cilium.io/en/stable/network/kubernetes/kubeproxy-free/

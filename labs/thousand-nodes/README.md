# Lab 5: Scale and Tune a 1,000-Node Kubernetes Control Plane with KWOK (`thousand-nodes`)

## Situation

Ledger plans to grow its primary `ledger-prod` Kubernetes cluster from 80 nodes to 1,000 nodes to host `phoenix-*` workloads. Before provisioning 1,000 real cloud machines, Ledger's platform team needs to validate how `kube-apiserver`, `etcd`, `kube-controller-manager`, and `kube-scheduler` behave at 1,000-node scale, measure quorum `LIST` versus watch-cache `LIST` latency, protect the API server with API Priority and Fairness (APF), and author a control-plane SLO dashboard.

Your task is to simulate 1,000 Kubernetes nodes on your laptop using KWOK (`v0.8.0`), schedule a 200-replica `phoenix-scale` workload across those nodes, configure APF guardrails, collect a real `/metrics` and latency baseline report, and build a Grafana control-plane SLO dashboard JSON.

**Environment and simulation disclosure:**
- `make up LAB=thousand-nodes` provisions a single-node `kind` cluster (`Kubernetes v1.37.0`) running `kwok-controller` (`v0.8.0`, both `kwok.yaml` and `stage-fast.yaml`, pinned to multi-arch digest) using an isolated kubeconfig at `.state/thousand-nodes/kubeconfig` (`0600`). `~/.kube/config` is never read or modified.
- All 1,000 worker nodes (`kwok-node-0001` through `kwok-node-1000`) and the 200 `phoenix-scale` pods are **simulated** by KWOK (`stage-fast.yaml`). This exercises the real `kube-apiserver`, `etcd`, `kube-controller-manager`, `kube-scheduler`, and APF code paths while avoiding real container runtime, kubelet, or CNI datapath overhead.
- **Measured memory:** ~1.07 GiB baseline with 1,000 KWOK nodes and 200 simulated pods, peaking at ~1.15 GiB at 400 simulated pods (single `kind` control-plane container via `docker stats --no-stream`), measured on Apple Silicon macOS (`arm64`) with Colima (`linux/arm64`, Docker 29.2.1); `lab.yaml` budgets `ram_gb: 4` for headroom.

## Build

Implement your scaling manifests, measurement script, and Grafana dashboard inside `work/thousand-nodes/`:

### 1. 1,000 Simulated KWOK Nodes

Register at least 1,000 KWOK nodes (`kwok-node-0001` .. `kwok-node-1000`) with:

- Annotation `kwok.x-k8s.io/node: fake`
- Label `type: kwok`
- Taint `kwok.x-k8s.io/node=fake:NoSchedule` (so real `kube-system` pods stay on the real `kind` node)
- Capacity/allocatable of `8` CPU, `16Gi` memory, and `110` pods

All 1,000 nodes must reach `Ready=True`.

### 2. Simulated Workload at Scale (`ledger-scale/phoenix-scale`)

Create namespace `ledger-scale`, ServiceAccount `wren-scale-client`, and Deployment `phoenix-scale` with:

- `replicas: 200`
- `nodeSelector: {type: kwok}` and toleration for `kwok.x-k8s.io/node:NoSchedule`
- Container image `registry.k8s.io/pause:3.10@sha256:ee6521f290b2168b6e0935a181d4cff9be1ac3f505666ef0e3c98fae8199917a`
- All 200 pods must reach `Running` and `Ready=True`, spread across at least 50 distinct KWOK nodes.

### 3. API Priority and Fairness (`config/apf.yaml`)

Create a `flowcontrol.apiserver.k8s.io/v1` `PriorityLevelConfiguration` named `wren-scale-guard` (`type: Limited`, `limitResponse.type: Queue`) and a matching `FlowSchema` named `wren-scale-guard` referencing `wren-scale-guard` for ServiceAccount `ledger-scale/wren-scale-client` listing/watching `nodes` and `pods`.

### 4. Control-Plane Baseline Report (`${DAYZERO_STATE_DIR}/scale-report.json`)

Measure quorum `LIST` (`GET /api/v1/nodes`) vs watch-cache `LIST` (`GET /api/v1/nodes?resourceVersion=0`), scrape `kube-apiserver` `/metrics`, and write `${DAYZERO_STATE_DIR}/scale-report.json` with:

- `kwok_nodes_ready` (`>= 1000`)
- `scale_pods_ready` (`>= 200`)
- `quorum_list_ms` (positive integer ms)
- `cached_list_ms` (positive integer ms)
- `apiserver_inflight_requests` (integer from `apiserver_current_inflight_requests`)
- `apiserver_requests_total` (integer summed from `apiserver_request_total`)
- `apf_priority_level` (`"wren-scale-guard"`)

### 5. Control-Plane SLO Grafana Dashboard (`config/control-plane-dashboard.json`)

Author a valid Grafana dashboard JSON with a non-empty `title` and at least 4 panels querying:

- `apiserver_request_duration_seconds_bucket` (p99 excluding `WATCH`)
- `apiserver_current_inflight_requests`
- `apiserver_flowcontrol_rejected_requests_total`
- `etcd_disk_wal_fsync_duration_seconds_bucket`

## Acceptance Criteria

Run `make check LAB=thousand-nodes` to execute the black-box acceptance suite in `labs/thousand-nodes/acceptance/`. Each criterion maps 1-to-1 to a test function:

1. `Test01_ThousandKWOKNodesReady`: At least 1,000 nodes labeled `type=kwok` report `Ready=True` alongside the real `kind` control-plane node.
2. `Test02_SimulatedWorkloadScheduledAcrossKWOKNodes`: Deployment `ledger-scale/phoenix-scale` has `>= 200` `ReadyReplicas` distributed across `>= 50` distinct KWOK nodes.
3. `Test03_APIPriorityAndFairnessConfigured`: `PriorityLevelConfiguration/wren-scale-guard` (`Limited`) and `FlowSchema/wren-scale-guard` (`Dangling=False`) exist and match.
4. `Test04_WatchCacheVsQuorumListAndMetrics`: `GET /api/v1/nodes?resourceVersion=0` returns `>= 1000` KWOK nodes, `/metrics` exposes core API server SLO metrics, and `${DAYZERO_STATE_DIR}/scale-report.json` is valid and accurate.
5. `Test05_ControlPlaneDashboardJSONValid`: `config/control-plane-dashboard.json` is valid JSON with `>= 4` panels covering all four required control-plane Prometheus metrics.
6. `Test06_ScaleChurnAndRecovery`: Scaling `phoenix-scale` from `200` to `250` and back to `200` converges cleanly on the 1,000 KWOK nodes.

## Milestones

Each milestone is sized for a 60-90 minute session.

### Milestone 1: 1,000 KWOK Nodes and Scale Workload (60-90 min)
- Register 1,000 KWOK nodes (`kwok-node-0001` .. `kwok-node-1000`) in parallel batches and deploy `ledger-scale/phoenix-scale` (`replicas: 200`).
- Verify with `make check LAB=thousand-nodes TEST='Test01|Test02'`.

### Milestone 2: API Priority and Fairness Guardrails (60-90 min)
- Author and apply `config/apf.yaml` (`PriorityLevelConfiguration` + `FlowSchema` `wren-scale-guard`) and verify `FlowSchema` status `Dangling=False`.
- Verify with `make check LAB=thousand-nodes TEST='Test03'`.

### Milestone 3: Watch Cache vs Quorum LIST Baseline and Grafana Dashboard (60-90 min)
- Measure quorum `LIST` vs `resourceVersion=0` cached `LIST`, scrape `/metrics`, write `${DAYZERO_STATE_DIR}/scale-report.json`, and author `config/control-plane-dashboard.json`.
- Verify the full suite with `make check LAB=thousand-nodes`.

## Break It

After all acceptance tests pass, inject these two scenarios against your cluster and record what you observe in `work/thousand-nodes/NOTES.md`:

1. **Measure quorum LIST vs watch-cache LIST back-to-back:**
   Run five back-to-back quorum lists (`for i in 1 2 3 4 5; do kubectl --kubeconfig .state/thousand-nodes/kubeconfig get --raw '/api/v1/nodes' >/dev/null; done`) versus five watch-cache lists (`'/api/v1/nodes?resourceVersion=0'`) timed with `time` and compare latency and `apiserver_request_duration_seconds_count` on `/metrics`.
2. **Test pod churn at 1,000-node scale:**
   Scale `phoenix-scale` to `400` replicas (`kubectl --kubeconfig .state/thousand-nodes/kubeconfig -n ledger-scale scale deployment/phoenix-scale --replicas=400`), watch `kubectl --kubeconfig .state/thousand-nodes/kubeconfig -n ledger-scale rollout status deployment/phoenix-scale`, inspect `apiserver_current_inflight_requests` on `/metrics`, then scale back to `200`.

## Explain It

Record concise written answers in `work/thousand-nodes/NOTES.md` and practice explaining them aloud:

### Senior Engineering Questions
1. **What KWOK proves and what it hides:** Which bottlenecks in a 1,000-node cluster does KWOK expose accurately, and which bottlenecks only appear on real nodes (CNI, kube-proxy, container image pulls, disk IOPS)?
2. **Watch cache and informer design:** Why can a single naive controller calling `List()` without `resourceVersion=0` on every reconcile loop destabilize a 1,000-node control plane?
3. **API Priority and Fairness:** How do `PriorityLevelConfiguration` (`nominalConcurrencyShares`, `lendablePercent`, queuing) and `FlowSchema` protect `kube-controller-manager` and `kube-scheduler` from noisy tenant clients?
4. **Control-plane SLOs:** Why do Kubernetes API server SLOs separate `LIST` from `GET`/`PUT` and exclude `WATCH` from p99 latency histograms?
5. **Single giant cluster vs multi-cluster fleet:** At what point should Ledger stop scaling one cluster and split into multiple clusters (and what operational costs does splitting introduce)?

### Predict, Try, Explain (`pca`, `cnpa`, `cca`, `cnpe`)

Work through all three prompts against your live 1,000-node cluster before reading any reference notes (reference explanations and official Kubernetes/Prometheus/Cilium documentation links live in `labs/thousand-nodes/solution/EXPLANATIONS.md`; do not open `solution/` until you have finished the lab):

1. **Quorum `LIST` vs `resourceVersion=0` watch cache (`cnpa/apis-provisioning/k8s-reconciliation-loop`, `cnpe/architecture-infra/networking-storage-compute`):**
   - *Predict:* Across 1,000 nodes, why is `GET /api/v1/nodes?resourceVersion=0` faster and cheaper for `etcd` than `GET /api/v1/nodes`, and what consistency trade-off does `resourceVersion=0` make?
   - *Try:* Execute Break It step 1 and inspect `scale-report.json`.
   - *Explain:* How do `client-go` informers combine initial `LIST` with `WATCH` bookmarks to minimize etcd load?

2. **Dashboarding p99 latency (`pca/alerting-dashboarding/dashboarding-basics`, `cnpe/observability-ops/deployment-metrics-kpis`):**
   - *Predict:* What happens to `histogram_quantile(0.99, ...)` on `apiserver_request_duration_seconds_bucket` if you forget `verb!="WATCH"`?
   - *Try:* Grep `apiserver_request_duration_seconds_bucket` in `kubectl --kubeconfig .state/thousand-nodes/kubeconfig get --raw /metrics` and compare the `verb` labels present.
   - *Explain:* Why must control-plane dashboards alert on p99 latency and APF rejections rather than average latency?

3. **Real-node `kube-proxy` iptables vs eBPF at 1,000 nodes (`cca/ebpf/ebpf-vs-iptables`):**
   - *Predict:* If this 1,000-node cluster ran real nodes with 5,000 Services, why would `kube-proxy` iptables mode become a CPU and latency bottleneck even if `kube-apiserver` is healthy?
   - *Try:* Inspect `kubectl --kubeconfig .state/thousand-nodes/kubeconfig -n kube-system get ds kube-proxy` on the real `kind` node to see how `kube-proxy` runs per node.
   - *Explain:* How does eBPF (`Cilium` `kubeProxyReplacement=true`) change service lookup complexity from `O(n)` to `O(1)`?

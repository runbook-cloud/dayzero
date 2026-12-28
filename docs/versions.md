# Pinned Versions and Official Documentation

Last verified: `2026-12-28`.

This file is the single source of truth for pinned tool, chart, container image, Lima guest image, and GitHub Actions versions used across `dayzero`.

## Baseline Compatibility Policy

1. **Go `1.27.5`:** Used across `tools/` and all Go labs (`GOTOOLCHAIN=local` in CI). Satisfies the Go `>= 1.26.0` requirement of OpenTelemetry Go SDK `v1.48.0`, Kubebuilder `v4.16.0`, and `controller-runtime v0.25.3`.
2. **Kubernetes `v1.37.0` default (`v1.36.4` for Cilium Labs 25-26):** 28 of 30 labs pin `kind v0.33.0`'s default `kindest/node:v1.37.0` multi-arch digest. Because Cilium `v1.20.6` is e2e-tested on Kubernetes `1.33-1.36`, Labs 25 and 26 pin `kindest/node:v1.36.4` until Cilium `v1.21` adds `1.37` support.
3. **Helm `v4.3.3`:** Helm 3 reaches EOL on `2027-02-10`. Helm 4 stays compatible with Helm 3 chart archives and matches the Helm version bundled in Argo CD `v3.6.7`, Flux `v2.10.2`, and vCluster `v0.38.1`.
4. **Lima `v2.3.2` with Ubuntu 26.04 LTS:** Standardized on SHA-256 pinned Ubuntu 26.04 LTS (`release-20261212`) with Ubuntu 24.04 LTS (`release-20261213`) recorded as fallback. Uses `vmType: vz` on macOS, `qemu` on Linux, and rootless `user-v2` networking.

## Verified Multi-Arch Container Image Digests (`linux/amd64` + `linux/arm64`)

Every digest below is a top-level multi-arch manifest list or OCI index verified to include both `linux/amd64` and `linux/arm64` platforms:

| Image Reference | Index Media Type | Platforms Verified | Used In |
|---|---|---|---|
| `docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5` | `application/vnd.oci.image.index.v1+json` | `linux/amd64`, `linux/arm64` | Default `kind` node image (28 labs) |
| `docker.io/kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed` | `application/vnd.oci.image.index.v1+json` | `linux/amd64`, `linux/arm64` | Cilium Labs 25 and 26 |
| `ghcr.io/loft-sh/vcluster-oss:0.38.1@sha256:bca084cbc79151e26a4f909edb6139e649541c477383ee4a6dd9819ce2ee44c7` | `application/vnd.oci.image.index.v1+json` | `linux/amd64`, `linux/arm64` | Virtual clusters (Labs 1, 6, 22) |
| `ghcr.io/loft-sh/kubernetes:v1.36.8@sha256:1be6869612bb3d3a1965b61b29753a4fba8465f739a841743b1854c9f88c6ce7` | `application/vnd.oci.image.index.v1+json` | `linux/amd64`, `linux/arm64` | Virtual cluster K8s distro (Labs 1, 6, 22) |
| `docker.io/coredns/coredns:1.14.2@sha256:e7e6440cfd1e919280958f5b5a6ab2b184d385bba774c12ad2a9e1e4183f90d9` | `application/vnd.docker.distribution.manifest.list.v2+json` | `linux/amd64`, `linux/arm64`, others | Optional CoreDNS inside vCluster |

## Core and Platform Pinned Tools

| Tool | Pinned Version | Chart / Image / Artifact | Official Docs | Key Notes (Verified `2026-12-28`) |
|---|---|---|---|---|
| **Go** | `1.27.5` | `https://go.dev/dl/go1.27.5.<os>-<arch>.tar.gz` | https://go.dev/doc/ | `GOTOOLCHAIN=local` in CI. |
| **kind** | `v0.33.0` | `kindest/node:v1.37.0` (default) and `v1.36.4` (Cilium labs) | https://kind.sigs.k8s.io/docs/user/quick-start/ | Always pass `--kubeconfig` on `create`, `export`, and `delete`; bind `extraPortMappings` to `127.0.0.1`. |
| **kubectl** | `v1.37.4` | `https://dl.k8s.io/release/v1.37.4/bin/<os>/<arch>/kubectl` | https://kubernetes.io/docs/reference/kubectl/ | Bundles Kustomize `v5.8.1`. Always pass `--kubeconfig` or isolated `KUBECONFIG`. |
| **Helm** | `v4.3.3` | `https://get.helm.sh/helm-v4.3.3-<os>-<arch>.tar.gz` | https://helm.sh/docs/ | Helm 3 EOL `2027-02-10`. Compatible with Helm 3 charts; defaults to Server-Side Apply. |
| **Lima** | `v2.3.2` | Ubuntu 26.04 LTS `release-20261212`: `amd64` `sha256:3deac6366b7ab3a2f0c60e96292362ec707ea245c8a5d3cbdff02f5afaa6f1c0`, `arm64` `sha256:7fd0f52ad740e2ab1b174b3019eded655ed9334a5815098eb0e8c0056b9ee950` (fallback: Ubuntu 24.04 LTS `release-20261213`) | https://lima-vm.io/docs/ | `vmType: vz` on macOS, `qemu` on Linux; rootless `user-v2` networking for multi-VM labs. |
| **vCluster (OSS)** | `v0.38.1` | Chart `vcluster` `0.38.1` (`https://charts.loft.sh`); images `ghcr.io/loft-sh/vcluster-oss:0.38.1` + `ghcr.io/loft-sh/kubernetes:v1.36.8` | https://www.vcluster.com/docs/vcluster/ | Installed via plain `helm` (no `vcluster` CLI). Override default `vcluster-pro` image to `vcluster-oss`, set `telemetry.enabled: false`, use embedded SQLite/Kine, `NodePort` + `extraSANs` + `exportKubeConfig.server`. |
| **KWOK** | `v0.8.0` | `kwok.yaml` + `stage-fast.yaml` (or charts `0.3.0`) | https://kwok.sigs.k8s.io/docs/ | `v0.8.0` removed the built-in default stage; always apply both `kwok.yaml` and `stage-fast.yaml`. |
| **Kueue** | `v0.21.2` | OCI chart `oci://registry.k8s.io/kueue/charts/kueue` `0.21.2` | https://kueue.sigs.k8s.io/docs/ | Built-in cert management (no `cert-manager`). `v1beta1` removed in `v0.21.0`; use `kueue.x-k8s.io/v1beta2` and `ClusterQueue.spec.cohortName`. |
| **Kubebuilder / controller-runtime / envtest** | Kubebuilder `v4.16.0`; `controller-runtime v0.25.3`; `setup-envtest v0.25.3` + `envtest-v1.37.0` | `k8s.io/* v0.37.0`, `controller-gen v0.22.0`, `kustomize v5.8.1` | https://book.kubebuilder.io/ and https://pkg.go.dev/sigs.k8s.io/controller-runtime | Aligns with Go `1.27.5` and Kubernetes `v1.37.0`. |
| **Argo CD** | `v3.6.7` | Chart `argo/argo-cd` `10.20.14` (`https://argoproj.github.io/argo-helm`); `argocd` CLI `v3.6.7` | https://argo-cd.readthedocs.io/en/stable/ | Run non-HA with `dex.enabled=false` and `server.insecure=true` (~400-600 MiB RAM). |
| **Flux** | `v2.10.2` | `flux` CLI `v2.10.2`; controllers (`source v1.10.3`, `kustomize v1.10.3`, `helm v1.7.3`, `notification v1.10.2`) | https://fluxcd.io/flux/ | Core 4 controllers use ~250-350 MiB RAM; supports `GitRepository`, `OCIRepository`, and `v1` Notification APIs. |
| **Argo Workflows** | `v4.1.8` | Chart `argo/argo-workflows` `2.0.23`; `argo` CLI `v4.1.8` | https://argo-workflows.readthedocs.io/en/release-4.1/ | `v3.7` is EOL. Lab 21 uses a small Go HTTP/S3 artifact server fixture pod (zero extra tools). |
| **Argo Events** | `v1.9.14` | Chart `argo/argo-events` `2.5.1` | https://argoproj.github.io/argo-events/ | Use NATS JetStream (`spec.jetstream`, `replicas: 1`); do not use deprecated `spec.nats`. |
| **Argo Rollouts** | `v1.11.0` | Chart `argo/argo-rollouts` `2.44.2`; plugin `kubectl-argo-rollouts v1.11.0` | https://argo-rollouts.readthedocs.io/en/stable/ | Supports both `strategy.canary` and `strategy.blueGreen` with native Prometheus `AnalysisTemplate`. |
| **Istio** | `1.32.2` (upgrade base `1.31.6`) | `istioctl 1.32.2`; charts `base`/`istiod`/`cni`/`ztunnel`/`gateway` `1.32.2` (`https://istio-release.storage.googleapis.com/charts`) | https://istio.io/latest/docs/ | Supports Sidecar and Ambient modes on `kindnet`. Keep separate from Cilium labs. |
| **Cilium / Cilium CLI / Hubble** | Cilium `v1.20.6`; CLI `v0.20.3`; Hubble `v1.20.6` | Chart `cilium` `1.20.6` (`https://helm.cilium.io/`); image `quay.io/cilium/cilium:v1.20.6` | https://docs.cilium.io/en/stable/ and https://docs.cilium.io/en/stable/observability/hubble/ | Pin `kindest/node:v1.36.4` in Labs 25-26 with `disableDefaultCNI: true` and `kubeProxyMode: none`. |
| **Kyverno** | `v1.20.0` | Chart `kyverno` `3.10.0` (`https://kyverno.github.io/kyverno/`); CLI `kyverno v1.20.0` | https://kyverno.io/docs/ | Ships both CEL `policies.kyverno.io/v1` and legacy `kyverno.io/v1`. Run 1 replica locally; scale admission temporarily for HA milestone. |
| **Backstage** | `v1.58.0` | `@backstage/create-app 0.9.5`; `node:24-trixie-slim`; Node.js `^24.15.0 \|\| ^26.13.0`; Yarn `4.13.0` | https://backstage.io/docs/ | Build TypeScript and container image with `NODE_OPTIONS="--max-old-space-size=3072"` before `make up`. |
| **Crossplane + Local Providers/Functions** | Crossplane `v2.5.0`; `provider-kubernetes v1.5.0`; `provider-helm v1.6.0`; `provider-nop v0.6.0`; `function-patch-and-transform v0.11.4`; `function-go-templating v0.13.4`; `function-auto-ready v0.7.6` | Chart `crossplane` `2.5.0` (`https://charts.crossplane.io/stable`); packages under `xpkg.crossplane.io/crossplane-contrib/*` | https://docs.crossplane.io/latest/ | `v1.20` is EOL. Uses Composition Functions and local providers only (zero cloud accounts). |
| **OpenCost** | `v1.122.0` | Chart `opencost` `2.5.37` (`oci://ghcr.io/opencost/charts/opencost`) | https://opencost.io/docs/configuration/on-prem/ | Local-only with `customPricing.enabled=true`, `provider=custom`, `cloudCost.enabled=false`. |
| **Jaeger** | `v2.23.0` | Image `jaegertracing/jaeger:2.23.0` | https://www.jaegertracing.io/docs/latest/ | OTel-Collector-based (`--config` YAML, native OTLP `4317`/`4318`, UI `16686`, `memstore` with `max_traces: 50000`). |
| **Prometheus / Alertmanager / Grafana / kube-prometheus-stack** | Prometheus `v3.17.0`; Alertmanager `v0.35.1`; Grafana `v13.4.1`; `kube-prometheus-stack 96.11.0` | Standalone charts `prometheus 31.3.3`, `alertmanager 2.6.0`, `oci://ghcr.io/grafana-community/helm-charts/grafana 15.7.0` | https://prometheus.io/docs/prometheus/latest/ and https://grafana.com/docs/grafana/latest/ | Prometheus v3 includes native OTLP receiver (`--web.enable-otlp-receiver`). Trim `kube-prometheus-stack` to 6h retention and 512 MiB cap. |
| **OpenTelemetry Collector / Operator / OBI / Go SDK** | Collector `v0.167.0` (chart `0.185.0`); Operator `v0.165.0` (chart `0.132.0`); OBI `v1.0.1` (chart `0.16.8`); Go SDK `v1.48.0` (`semconv/v1.45.0`) | `otel/opentelemetry-collector-contrib:0.167.0`; `go.opentelemetry.io/otel v1.48.0` | https://opentelemetry.io/docs/ | Operator uses `autoGenerateCert.enabled=true` (no `cert-manager`). OBI provides eBPF zero-code Go instrumentation on kernel `>= 5.8` with BTF. |
| **Loki** | `v3.7.11` | OCI chart `oci://ghcr.io/grafana-community/helm-charts/loki` `22.8.0`; image `grafana/loki:3.7.11` | https://grafana.com/docs/loki/latest/setup/install/helm/ | Use `deploymentMode: Monolithic` and disable `chunksCache` and `resultsCache` (~150-300 MiB instead of >9 GiB). Ingest via native `/otlp/v1/logs`. |
| **containerlab and FRR** | containerlab `v0.83.0`; FRR `10.7.1` | `quay.io/frrouting/frr:containerlab-10.7.1` (`amd64`/`arm64`) | https://containerlab.dev/ and https://docs.frrouting.org/ | Multi-arch native FRR inside a 2 GB Lima VM (Lab 11) and as external BGP peer container (Lab 26). |
| **Chaos Mesh** | `v2.8.10` | Chart `chaos-mesh/chaos-mesh` `2.8.10` (`https://charts.chaos-mesh.org`) | https://chaos-mesh.org/docs/ | Set `chaosDaemon.runtime=containerd` and `chaosDaemon.socketPath=/run/containerd/containerd.sock`; runtime webhook cert generation (no committed keys). |
| **OpenTofu + Local Providers** | OpenTofu `v1.13.13`; `tehcyx/kind v0.13.0`; `kreuzwerker/docker v4.7.0`; `hashicorp/kubernetes v3.6.0`; `hashicorp/helm v3.3.0` | Binary `tofu v1.13.13` | https://opentofu.org/docs/ | Always pass explicit `kubeconfig_path` / `config_path` so `~/.kube/config` is never touched. |
| **Gitea and Gitea Runner** | Gitea `v28.5.0`; Gitea Runner `v6.2.1` | `docker.gitea.com/gitea:28.5.0-rootless`; `gitea/runner:6.2.1` | https://docs.gitea.com/ | Always pin `28.5.0-rootless` (do not use chart `12.7.0` default `1.27.0`). `gitea/runner` replaces deprecated `gitea/act_runner`. Includes built-in OCI Packages registry. |
| **Linters and Security Scanners** | `golangci-lint v2.16.0`; `shellcheck v0.12.0`; `govulncheck v1.8.0`; `actionlint v1.7.7`; `zizmor v1.33.1` | Verified release archives and Go sumdb | https://golangci-lint.run/docs/ and https://www.shellcheck.net/wiki/ | `golangci-lint` uses v2 schema; `shellcheck -S style` on all Bash scripts; `zizmor --offline --min-severity medium` on workflows. |

## Additional Approved Certification and Supply-Chain Tools

These tools were explicitly approved to cover Gateway API CRDs, offline supply-chain security, live HPA scaling, and the five official CNPE exam tools not covered in Labs 1-29:

| Tool | Pinned Version | Artifact / Chart | Official Docs | Labs | Purpose |
|---|---|---|---|---|---|
| **Kubernetes Gateway API CRDs** | `v1.6.3` | `standard-install.yaml` | https://gateway-api.sigs.k8s.io/ | 23, 24, 25 | Mandatory YAML CRDs for Istio Ambient waypoints and Cilium Gateway API (zero daemon or CLI). |
| **Trivy** | `v0.77.0` | `trivy` / `ghcr.io/aquasecurity/trivy:0.77.0` | https://trivy.dev/docs/latest/ | 14, 18, 29 | Single Go binary for container vulnerability scanning, CycloneDX/SPDX SBOM generation, and optional IaC checks. |
| **Cosign** | `v3.1.7` | `cosign` / `ghcr.io/sigstore/cosign/cosign:v3.1.7` | https://docs.sigstore.dev/cosign/system_config/installation/ | 14, 27, 29 | Offline static-keypair OCI signing (`--tlog-upload=false`), Kyverno `verifyImages`, and SBOM attestation. |
| **Flagger** | `v1.45.0` | Chart `flagger` `1.45.0` (`https://flagger.app`) | https://docs.flagger.app/ | 30 | Official CNPE progressive delivery tool (Round 1). |
| **Linkerd** | `edge-26.12.5` | CLI + charts `linkerd-crds`, `linkerd-control-plane` (`https://helm.linkerd.io/edge`) | https://linkerd.io/2-edge/overview/ | 30 | Official CNPE service mesh tool (Round 2), using offline OpenSSL certificates. |
| **OPA Gatekeeper** | `v3.24.0` | Chart `gatekeeper` `3.24.0` (`https://open-policy-agent.github.io/gatekeeper/charts`) | https://open-policy-agent.github.io/gatekeeper/website/docs/ | 30 | Official CNPE admission policy engine (Round 1), self-generating webhook certs. |
| **Tekton Pipelines and CLI** | Pipelines `v1.20.0`; `tkn v0.47.1` | `release.yaml` + `tkn` binary | https://tekton.dev/docs/ | 30 | Official CNPE Kubernetes-native CI/CD tool (Round 1). |
| **OPA (CLI)** | `v1.23.3` | Binary `opa` | https://www.openpolicyagent.org/docs/latest/ | 18, 30 | Official CNPE policy CLI (Round 1) and Rego policy evaluation over `tofu show -json` (Lab 18). |
| **`metrics-server`** | `v0.9.2` | `kubernetes-sigs/metrics-server` (~40 MiB RAM) | https://github.com/kubernetes-sigs/metrics-server | 29, 30 | Enables live `HorizontalPodAutoscaler` and `kubectl top` (`--kubelet-insecure-tls` in `kind`). |

## Zero-New-Tool Defaults and Excluded Tools

To keep the tool surface minimal and stay within the 16 GB RAM budget, the following zero-new-tool defaults are recorded:

- **Lab 21 (`jobs-as-graphs`):** Uses a small in-lab Go HTTP/S3 artifact fixture server pod (~30 MiB) instead of adding `pgsty/silo`.
- **Labs 22 and 27 (`two-ways-to-reconcile`, `rules-that-enforce-themselves`):** Reuse Gitea `v28.5.0`'s built-in Packages OCI registry (with `cosign --new-bundle-format=false` where needed) instead of adding a standalone `distribution` registry.
- **Lab 29 (`self-service-platform`):** Reuses `kind`'s built-in `rancher.io/local-path` StorageClass (covering `StorageClass`, `WaitForFirstConsumer`, `Retain` vs `Delete`, `StatefulSet`, and per-tenant storage quotas) instead of adding `csi-driver-host-path` and `external-snapshotter`.
- **Explicitly excluded tools:** `cert-manager`, `metallb`, Promtail/Grafana Alloy, Syft, Grype, Conftest, Pushgateway, and External Secrets Operator are not installed.

## Verified `linux/amd64` CI Tool Checksums

Used by `.github/workflows/ci.yml` to verify downloaded binaries before execution:

| Tool | Version | Artifact | Verified SHA-256 / Go Sumdb Hash |
|---|---|---|---|
| `go` | `1.27.5` | `go1.27.5.linux-amd64.tar.gz` | `174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91` |
| `kind` | `v0.33.0` | `kind-linux-amd64` | `aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d` |
| `kubectl` | `v1.37.4` | `kubectl` | `dbb78632a3ce9f64c5dbe98bf4200d3063ef67f806745cdf95caf0e1497f4ca8` |
| `helm` | `v4.3.3` | `helm-v4.3.3-linux-amd64.tar.gz` | `6cdf79e68da335e67f615c89c9ff090ff4733dbfef5ee8fd5f93ffbdd7460656` |
| `golangci-lint` | `v2.16.0` | `golangci-lint-2.16.0-linux-amd64.tar.gz` | `9bb2f6f4a1d527a30f4dbf185efcb6435e86578f3bef62eb0a476467ca15e758` |
| `shellcheck` | `v0.12.0` | `shellcheck-v0.12.0.linux.x86_64.tar.xz` | `28827970d4166f58329182a0593f506ea54b40e34f18414ff43392baff9dc754` |
| `actionlint` | `v1.7.7` | `actionlint_1.7.7_linux_amd64.tar.gz` | `023070a287cd8cccd71515fedc843f1985bf96c436b7effaecce67290e7e0757` |
| `zizmor` | `v1.33.1` | `zizmor-x86_64-unknown-linux-gnu.tar.gz` | `3e6a301c7a820a2501915f5a9de8c0486da82bdec7965f068477538a98743d43` |
| `govulncheck` | `v1.8.0` | `golang.org/x/vuln@v1.8.0` | `h1:clG4qBU6zH5VKjti8n5j8BBuYzoSha392xXMkXS351U=` |

## Pinned GitHub Actions Commit SHAs

Every third-party GitHub Action in `.github/workflows/` is pinned to a full 40-character commit SHA:

| Action | Version Tag | Full 40-Character Commit SHA | Usage |
|---|---|---|---|
| `actions/checkout` | `v7.0.1` | `3d3c42e5aac5ba805825da76410c181273ba90b1` | All workflow jobs (`persist-credentials: false`) |
| `actions/setup-go` | `v7.1.0` | `d8cbb8045d7f43706b9177cceb36c1f91a6644d5` | Go `1.27.5` with `GOTOOLCHAIN: local` |
| `actions/cache` | `v6.1.0` | `55cc8345863c7cc4c66a329aec7e433d2d1c52a9` | Optional Go build/module cache |
| `golangci/golangci-lint-action` | `v10.0.0` | `7ea8a6a1a5d2fe712d3dd4b2c555144a110eb5b6` | Available if Action-based linting is preferred over direct SHA-verified binary |
| `helm/kind-action` | `v1.15.2` | `ea822c7bf1874f08e5a491df991c228edffc3376` | Available if Action-based `kind` install is preferred over direct SHA-verified binary |
| `opentofu/setup-opentofu` | `v2.0.2` | `a1320f892987e89d278cc92dc5adc984fb93aca4` | Lab 18 OpenTofu CI (`1.13.13`) |
| `github/codeql-action/*` | `v4.39.7` | `536ab0cf61cdc964bbc218ac93b5274e7c297b2c` | `codeql.yml` and `scorecard.yml` |
| `ossf/scorecard-action` | `v2.6.0` | `23f22cd43608bae7a1f1fa2603d7314dee9538a5` | `scorecard.yml` |

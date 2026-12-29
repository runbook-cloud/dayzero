#!/usr/bin/env bash
set -euo pipefail

# Provision Lab 27 (rules-that-enforce-themselves): single-node kind v1.37.0
# cluster with Kyverno v1.20.0 (admission, background, cleanup, and reports
# controllers with PolicyException enabled and all images pinned to multi-arch
# digests) plus the phoenix namespace.

if [ -z "${DAYZERO_REPO_ROOT:-}" ] || [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ] || [ -z "${DAYZERO_CLUSTER_PREFIX:-}" ]; then
  echo "error: DAYZERO_REPO_ROOT, DAYZERO_STATE_DIR, DAYZERO_KUBECONFIG, and DAYZERO_CLUSTER_PREFIX must be set" >&2
  exit 2
fi

KIND_NODE_IMAGE="docker.io/kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
KYVERNO_CHART_REPO="https://kyverno.github.io/kyverno/"
KYVERNO_CHART_VERSION="3.10.0"
KYVERNO_ADMISSION_TAG="v1.20.0@sha256:9de49c5416ea536f00a205527197ac048abdf32c5a75d633cd9afff8928f359d"
KYVERNO_PRE_TAG="v1.20.0@sha256:339067e083430e0c97007541bef9cfdbac89bee13f7228772c77ae8aead14b8b"
KYVERNO_BG_TAG="v1.20.0@sha256:c72df38320a48fc9de10f9d23d087a117853bb08207b7f60f6d1e8457fb3ddb7"
KYVERNO_CLEANUP_TAG="v1.20.0@sha256:0f9ce0c203561c52499e871a987ff987371f57385fcafe7af1a01dfd6db1feee"
KYVERNO_REPORTS_TAG="v1.20.0@sha256:f54e3cc106fadb1a615d0ec11c42f741f51d3580a5f70dfbe7bd7ec58864ef03"

mkdir -p "${DAYZERO_STATE_DIR}/kube-cache" "${DAYZERO_STATE_DIR}/helm/cache" "${DAYZERO_STATE_DIR}/helm/config" "${DAYZERO_STATE_DIR}/helm/data"
chmod 700 "${DAYZERO_STATE_DIR}"

export HELM_CACHE_HOME="${DAYZERO_STATE_DIR}/helm/cache"
export HELM_CONFIG_HOME="${DAYZERO_STATE_DIR}/helm/config"
export HELM_DATA_HOME="${DAYZERO_STATE_DIR}/helm/data"
export KUBECACHEDIR="${DAYZERO_STATE_DIR}/kube-cache"

KIND_CONFIG="${DAYZERO_STATE_DIR}/kind-config.yaml"

kind_cluster_exists() {
  local target="$1"
  local existing
  while IFS= read -r existing; do
    if [ "${existing}" = "${target}" ]; then
      return 0
    fi
  done < <(kind get clusters 2>/dev/null || true)
  return 1
}

cat > "${KIND_CONFIG}" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
EOF

if kind_cluster_exists "${DAYZERO_CLUSTER_PREFIX}"; then
  echo "Reusing existing kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind export kubeconfig --name "${DAYZERO_CLUSTER_PREFIX}" --kubeconfig "${DAYZERO_KUBECONFIG}"
else
  echo "Creating kind cluster ${DAYZERO_CLUSTER_PREFIX}"
  kind create cluster \
    --name "${DAYZERO_CLUSTER_PREFIX}" \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --config "${KIND_CONFIG}" \
    --wait 120s
fi
chmod 600 "${DAYZERO_KUBECONFIG}"

KYVERNO_TGZ="${DAYZERO_STATE_DIR}/helm/kyverno-${KYVERNO_CHART_VERSION}.tgz"
if [ ! -f "${KYVERNO_TGZ}" ]; then
  KUBECONFIG="${DAYZERO_KUBECONFIG}" helm pull kyverno \
    --kubeconfig "${DAYZERO_KUBECONFIG}" \
    --repo "${KYVERNO_CHART_REPO}" \
    --version "${KYVERNO_CHART_VERSION}" \
    --destination "${DAYZERO_STATE_DIR}/helm" >/dev/null
fi

echo "Installing Kyverno v1.20.0 (all 4 controllers, PolicyException enabled)"
KUBECONFIG="${DAYZERO_KUBECONFIG}" helm upgrade --install kyverno "${KYVERNO_TGZ}" \
  --kubeconfig "${DAYZERO_KUBECONFIG}" \
  --namespace kyverno \
  --create-namespace \
  --set admissionController.replicas=1 \
  --set backgroundController.replicas=1 \
  --set cleanupController.replicas=1 \
  --set reportsController.replicas=1 \
  --set features.policyExceptions.enabled=true \
  --set "features.policyExceptions.namespace=*" \
  --set "admissionController.container.image.tag=${KYVERNO_ADMISSION_TAG}" \
  --set "admissionController.initContainer.image.tag=${KYVERNO_PRE_TAG}" \
  --set "backgroundController.image.tag=${KYVERNO_BG_TAG}" \
  --set "cleanupController.image.tag=${KYVERNO_CLEANUP_TAG}" \
  --set "reportsController.image.tag=${KYVERNO_REPORTS_TAG}" >/dev/null

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kyverno rollout status deployment/kyverno-admission-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kyverno rollout status deployment/kyverno-background-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kyverno rollout status deployment/kyverno-cleanup-controller --timeout=180s >/dev/null
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n kyverno rollout status deployment/kyverno-reports-controller --timeout=180s >/dev/null

echo "Configuring phoenix namespace and background-controller RBAC for NetworkPolicy generation"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<EOF >/dev/null
apiVersion: v1
kind: Namespace
metadata:
  name: phoenix
  labels:
    ledger.io/policy-scope: enforced
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kyverno-generate-networkpolicies
  labels:
    rbac.kyverno.io/aggregate-to-background-controller: "true"
rules:
  - apiGroups: ["networking.k8s.io"]
    resources: ["networkpolicies"]
    verbs: ["get", "list", "watch", "create", "update", "patch", "delete"]
EOF

echo "Waiting for Kyverno admission webhook to accept policies"
for _ in $(seq 1 30); do
  if kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply --dry-run=server -f - <<'EOF' >/dev/null 2>&1
apiVersion: policies.kyverno.io/v1
kind: ValidatingPolicy
metadata:
  name: readiness-probe-vpol
spec:
  validationActions: [Audit]
  matchConstraints:
    resourceRules:
      - apiGroups: [""]
        apiVersions: ["v1"]
        operations: ["CREATE"]
        resources: ["pods"]
  validations:
    - expression: "true"
      message: "ok"
EOF
  then
    break
  fi
  sleep 2
done

echo "Cluster ${DAYZERO_CLUSTER_PREFIX} ready with Kyverno v1.20.0"

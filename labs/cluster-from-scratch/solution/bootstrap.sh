#!/usr/bin/env bash
set -euo pipefail

# Bootstrap a three-node HA Kubernetes v1.37.4 control plane from scratch
# across the three Lima VMs provisioned by env/up.sh (zero kubeadm).

if [ -z "${DAYZERO_STATE_DIR:-}" ] || [ -z "${DAYZERO_KUBECONFIG:-}" ]; then
  echo "error: DAYZERO_STATE_DIR and DAYZERO_KUBECONFIG must be set" >&2
  exit 2
fi

NODES_FILE="${DAYZERO_STATE_DIR}/nodes.env"
if [ ! -f "${NODES_FILE}" ]; then
  echo "error: ${NODES_FILE} not found; run make up LAB=cluster-from-scratch first" >&2
  exit 2
fi

# shellcheck disable=SC1090
source "${NODES_FILE}"

PKI_DIR="${DAYZERO_STATE_DIR}/pki"
CFG_DIR="${DAYZERO_STATE_DIR}/configs"
rm -rf "${PKI_DIR}" "${CFG_DIR}"
mkdir -p "${PKI_DIR}" "${CFG_DIR}"
chmod 700 "${PKI_DIR}" "${CFG_DIR}"

gen_ca() {
  local name="$1"
  local cn="$2"
  openssl genrsa -out "${PKI_DIR}/${name}.key" 2048 >/dev/null 2>&1
  openssl req -x509 -new -nodes -key "${PKI_DIR}/${name}.key" \
    -subj "/CN=${cn}" -days 365 \
    -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,digitalSignature,keyEncipherment,keyCertSign,cRLSign" \
    -out "${PKI_DIR}/${name}.crt" >/dev/null 2>&1
}

gen_cert() {
  local name="$1"
  local ca="$2"
  local subj="$3"
  local ext="$4"
  local ext_file="${PKI_DIR}/${name}.ext"
  printf '%s\n' "${ext}" > "${ext_file}"
  openssl genrsa -out "${PKI_DIR}/${name}.key" 2048 >/dev/null 2>&1
  openssl req -new -key "${PKI_DIR}/${name}.key" -subj "${subj}" \
    -out "${PKI_DIR}/${name}.csr" >/dev/null 2>&1
  openssl x509 -req -in "${PKI_DIR}/${name}.csr" \
    -CA "${PKI_DIR}/${ca}.crt" -CAkey "${PKI_DIR}/${ca}.key" -CAcreateserial \
    -out "${PKI_DIR}/${name}.crt" -days 365 -extfile "${ext_file}" >/dev/null 2>&1
  rm -f "${PKI_DIR}/${name}.csr" "${ext_file}"
}

echo "Generating cluster PKI and etcd PKI"
gen_ca "ca" "ledger-kubernetes-ca"
gen_ca "etcd-ca" "ledger-etcd-ca"

openssl genrsa -out "${PKI_DIR}/sa.key" 2048 >/dev/null 2>&1
openssl rsa -in "${PKI_DIR}/sa.key" -pubout -out "${PKI_DIR}/sa.pub" >/dev/null 2>&1

gen_cert "admin" "ca" "/CN=admin/O=system:masters" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

gen_cert "apiserver" "ca" "/CN=kube-apiserver" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth,clientAuth
subjectAltName=DNS:kubernetes,DNS:kubernetes.default,DNS:kubernetes.default.svc,DNS:kubernetes.default.svc.cluster.local,DNS:localhost,DNS:cp1,DNS:cp2,DNS:cp3,IP:127.0.0.1,IP:10.96.0.1,IP:${CP1_IP},IP:${CP2_IP},IP:${CP3_IP}"

gen_cert "apiserver-kubelet-client" "ca" "/CN=kube-apiserver-kubelet-client/O=system:masters" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

gen_cert "apiserver-etcd-client" "etcd-ca" "/CN=kube-apiserver-etcd-client" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

gen_cert "controller-manager" "ca" "/CN=system:kube-controller-manager/O=system:kube-controller-manager" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

gen_cert "scheduler" "ca" "/CN=system:kube-scheduler/O=system:kube-scheduler" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

gen_cert "kube-proxy" "ca" "/CN=system:kube-proxy/O=system:node-proxier" \
  "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=clientAuth"

for pair in "cp1:${CP1_IP}" "cp2:${CP2_IP}" "cp3:${CP3_IP}"; do
  node="${pair%%:*}"
  ip="${pair#*:}"
  gen_cert "etcd-${node}" "etcd-ca" "/CN=${node}" \
    "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth,clientAuth
subjectAltName=DNS:${node},DNS:localhost,IP:127.0.0.1,IP:${ip}"

  gen_cert "kubelet-${node}" "ca" "/CN=system:node:${node}/O=system:nodes" \
    "basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth,clientAuth
subjectAltName=DNS:${node},IP:${ip}"
done

ENC_KEY="$(openssl rand -base64 32)"
cat > "${PKI_DIR}/encryption-config.yaml" <<EOF
apiVersion: apiserver.config.k8s.io/v1
kind: EncryptionConfiguration
resources:
  - resources:
      - secrets
    providers:
      - aescbc:
          keys:
            - name: key1
              secret: ${ENC_KEY}
      - identity: {}
EOF

b64_file() {
  base64 < "$1" | tr -d '\n'
}

write_kubeconfig() {
  local out="$1"
  local server="$2"
  local user="$3"
  local cert="$4"
  local key="$5"
  local ca_b64 cert_b64 key_b64
  ca_b64="$(b64_file "${PKI_DIR}/ca.crt")"
  cert_b64="$(b64_file "${cert}")"
  key_b64="$(b64_file "${key}")"
  cat > "${out}" <<EOF
apiVersion: v1
kind: Config
clusters:
  - name: ledger-ha
    cluster:
      certificate-authority-data: ${ca_b64}
      server: ${server}
contexts:
  - name: ${user}@ledger-ha
    context:
      cluster: ledger-ha
      user: ${user}
current-context: ${user}@ledger-ha
users:
  - name: ${user}
    user:
      client-certificate-data: ${cert_b64}
      client-key-data: ${key_b64}
EOF
  chmod 600 "${out}"
}

write_kubeconfig "${DAYZERO_KUBECONFIG}" "https://127.0.0.1:${API_PORT}" "admin" "${PKI_DIR}/admin.crt" "${PKI_DIR}/admin.key"
write_kubeconfig "${CFG_DIR}/admin.kubeconfig" "https://127.0.0.1:6443" "admin" "${PKI_DIR}/admin.crt" "${PKI_DIR}/admin.key"
write_kubeconfig "${CFG_DIR}/controller-manager.kubeconfig" "https://127.0.0.1:6443" "system:kube-controller-manager" "${PKI_DIR}/controller-manager.crt" "${PKI_DIR}/controller-manager.key"
write_kubeconfig "${CFG_DIR}/scheduler.kubeconfig" "https://127.0.0.1:6443" "system:kube-scheduler" "${PKI_DIR}/scheduler.crt" "${PKI_DIR}/scheduler.key"
write_kubeconfig "${CFG_DIR}/kube-proxy.kubeconfig" "https://127.0.0.1:6443" "system:kube-proxy" "${PKI_DIR}/kube-proxy.crt" "${PKI_DIR}/kube-proxy.key"

for node in cp1 cp2 cp3; do
  write_kubeconfig "${CFG_DIR}/kubelet-${node}.kubeconfig" "https://127.0.0.1:6443" "system:node:${node}" "${PKI_DIR}/kubelet-${node}.crt" "${PKI_DIR}/kubelet-${node}.key"
done

configure_node() {
  local node="$1"
  local vm="$2"
  local ip="$3"
  local idx="$4"
  local pod_cidr="10.244.${idx}.0/24"
  local bundle="${CFG_DIR}/bundle-${node}.tar.gz"
  local stage="${CFG_DIR}/stage-${node}"

  rm -rf "${stage}"
  mkdir -p "${stage}/pki" "${stage}/kube"

  cp \
    "${PKI_DIR}/ca.crt" \
    "${PKI_DIR}/ca.key" \
    "${PKI_DIR}/etcd-ca.crt" \
    "${PKI_DIR}/apiserver.crt" \
    "${PKI_DIR}/apiserver.key" \
    "${PKI_DIR}/apiserver-kubelet-client.crt" \
    "${PKI_DIR}/apiserver-kubelet-client.key" \
    "${PKI_DIR}/apiserver-etcd-client.crt" \
    "${PKI_DIR}/apiserver-etcd-client.key" \
    "${PKI_DIR}/sa.key" \
    "${PKI_DIR}/sa.pub" \
    "${PKI_DIR}/encryption-config.yaml" \
    "${stage}/pki/"

  cp "${PKI_DIR}/etcd-${node}.crt" "${stage}/pki/etcd.crt"
  cp "${PKI_DIR}/etcd-${node}.key" "${stage}/pki/etcd.key"
  cp "${PKI_DIR}/kubelet-${node}.crt" "${stage}/pki/kubelet.crt"
  cp "${PKI_DIR}/kubelet-${node}.key" "${stage}/pki/kubelet.key"

  cp \
    "${CFG_DIR}/admin.kubeconfig" \
    "${CFG_DIR}/controller-manager.kubeconfig" \
    "${CFG_DIR}/scheduler.kubeconfig" \
    "${CFG_DIR}/kube-proxy.kubeconfig" \
    "${stage}/kube/"
  cp "${CFG_DIR}/kubelet-${node}.kubeconfig" "${stage}/kube/kubelet.kubeconfig"

  COPYFILE_DISABLE=1 tar -czf "${bundle}" -C "${stage}" .
  limactl copy "${bundle}" "${vm}:/tmp/node-bundle.tar.gz" >/dev/null
  rm -rf "${stage}" "${bundle}"

  limactl shell "${vm}" -- sudo bash -s -- "${node}" "${ip}" "${pod_cidr}" "${CP1_IP}" "${CP2_IP}" "${CP3_IP}" "${CLUSTER_IFACE:-lima0}" <<'EOF'
set -euo pipefail
NODE="$1"
NODE_IP="$2"
POD_CIDR="$3"
CP1_IP="$4"
CP2_IP="$5"
CP3_IP="$6"
CLUSTER_IFACE="$7"

mkdir -p /etc/kubernetes/pki /var/lib/etcd /var/lib/kubelet /var/lib/kube-proxy /etc/cni/net.d
tar -xzf /tmp/node-bundle.tar.gz -C /tmp
cp -f /tmp/pki/* /etc/kubernetes/pki/
cp -f /tmp/kube/* /etc/kubernetes/
rm -rf /tmp/pki /tmp/kube /tmp/node-bundle.tar.gz
chmod 600 /etc/kubernetes/pki/*.key /etc/kubernetes/pki/encryption-config.yaml /etc/kubernetes/*.kubeconfig

# Pod subnet CNI bridge + inter-node static routes.
cat > /etc/cni/net.d/10-bridge.conf <<CNI
{
  "cniVersion": "1.0.0",
  "name": "bridge",
  "type": "bridge",
  "bridge": "cnio0",
  "isGateway": true,
  "ipMasq": true,
  "ipam": {
    "type": "host-local",
    "ranges": [
      [{"subnet": "${POD_CIDR}"}]
    ],
    "routes": [{"dst": "0.0.0.0/0"}]
  }
}
CNI

cat > /etc/cni/net.d/99-loopback.conf <<'LO'
{
  "cniVersion": "1.0.0",
  "name": "lo",
  "type": "loopback"
}
LO

if [ "${NODE}" != "cp1" ]; then ip route replace 10.244.1.0/24 via "${CP1_IP}" dev "${CLUSTER_IFACE}"; fi
if [ "${NODE}" != "cp2" ]; then ip route replace 10.244.2.0/24 via "${CP2_IP}" dev "${CLUSTER_IFACE}"; fi
if [ "${NODE}" != "cp3" ]; then ip route replace 10.244.3.0/24 via "${CP3_IP}" dev "${CLUSTER_IFACE}"; fi

cat > /etc/systemd/system/etcd.service <<UNIT
[Unit]
Description=etcd
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/etcd \\
  --name=${NODE} \\
  --cert-file=/etc/kubernetes/pki/etcd.crt \\
  --key-file=/etc/kubernetes/pki/etcd.key \\
  --peer-cert-file=/etc/kubernetes/pki/etcd.crt \\
  --peer-key-file=/etc/kubernetes/pki/etcd.key \\
  --trusted-ca-file=/etc/kubernetes/pki/etcd-ca.crt \\
  --peer-trusted-ca-file=/etc/kubernetes/pki/etcd-ca.crt \\
  --peer-client-cert-auth=true \\
  --client-cert-auth=true \\
  --initial-advertise-peer-urls=https://${NODE_IP}:2380 \\
  --listen-peer-urls=https://${NODE_IP}:2380 \\
  --listen-client-urls=https://${NODE_IP}:2379,https://127.0.0.1:2379 \\
  --advertise-client-urls=https://${NODE_IP}:2379 \\
  --initial-cluster-token=ledger-etcd-cluster \\
  --initial-cluster=cp1=https://${CP1_IP}:2380,cp2=https://${CP2_IP}:2380,cp3=https://${CP3_IP}:2380 \\
  --initial-cluster-state=new \\
  --data-dir=/var/lib/etcd
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/kube-apiserver.service <<UNIT
[Unit]
Description=Kubernetes API Server
After=etcd.service
Wants=etcd.service

[Service]
ExecStart=/usr/local/bin/kube-apiserver \\
  --advertise-address=${NODE_IP} \\
  --allow-privileged=true \\
  --anonymous-auth=false \\
  --authorization-mode=Node,RBAC \\
  --bind-address=0.0.0.0 \\
  --client-ca-file=/etc/kubernetes/pki/ca.crt \\
  --enable-admission-plugins=NodeRestriction \\
  --encryption-provider-config=/etc/kubernetes/pki/encryption-config.yaml \\
  --etcd-cafile=/etc/kubernetes/pki/etcd-ca.crt \\
  --etcd-certfile=/etc/kubernetes/pki/apiserver-etcd-client.crt \\
  --etcd-keyfile=/etc/kubernetes/pki/apiserver-etcd-client.key \\
  --etcd-servers=https://${CP1_IP}:2379,https://${CP2_IP}:2379,https://${CP3_IP}:2379 \\
  --kubelet-certificate-authority=/etc/kubernetes/pki/ca.crt \\
  --kubelet-client-certificate=/etc/kubernetes/pki/apiserver-kubelet-client.crt \\
  --kubelet-client-key=/etc/kubernetes/pki/apiserver-kubelet-client.key \\
  --kubelet-preferred-address-types=InternalIP,ExternalIP,Hostname \\
  --secure-port=6443 \\
  --service-account-issuer=https://kubernetes.default.svc.cluster.local \\
  --service-account-key-file=/etc/kubernetes/pki/sa.pub \\
  --service-account-signing-key-file=/etc/kubernetes/pki/sa.key \\
  --service-cluster-ip-range=10.96.0.0/16 \\
  --tls-cert-file=/etc/kubernetes/pki/apiserver.crt \\
  --tls-private-key-file=/etc/kubernetes/pki/apiserver.key
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/kube-controller-manager.service <<UNIT
[Unit]
Description=Kubernetes Controller Manager
After=kube-apiserver.service

[Service]
ExecStart=/usr/local/bin/kube-controller-manager \\
  --allocate-node-cidrs=true \\
  --authentication-kubeconfig=/etc/kubernetes/controller-manager.kubeconfig \\
  --authorization-kubeconfig=/etc/kubernetes/controller-manager.kubeconfig \\
  --bind-address=127.0.0.1 \\
  --cluster-cidr=10.244.0.0/16 \\
  --cluster-name=ledger-ha \\
  --cluster-signing-cert-file=/etc/kubernetes/pki/ca.crt \\
  --cluster-signing-key-file=/etc/kubernetes/pki/ca.key \\
  --kubeconfig=/etc/kubernetes/controller-manager.kubeconfig \\
  --leader-elect=true \\
  --root-ca-file=/etc/kubernetes/pki/ca.crt \\
  --service-account-private-key-file=/etc/kubernetes/pki/sa.key \\
  --service-cluster-ip-range=10.96.0.0/16 \\
  --use-service-account-credentials=true
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/kube-scheduler.service <<UNIT
[Unit]
Description=Kubernetes Scheduler
After=kube-apiserver.service

[Service]
ExecStart=/usr/local/bin/kube-scheduler \\
  --authentication-kubeconfig=/etc/kubernetes/scheduler.kubeconfig \\
  --authorization-kubeconfig=/etc/kubernetes/scheduler.kubeconfig \\
  --bind-address=127.0.0.1 \\
  --kubeconfig=/etc/kubernetes/scheduler.kubeconfig \\
  --leader-elect=true
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

cat > /var/lib/kubelet/kubelet-config.yaml <<KCFG
apiVersion: kubelet.config.k8s.io/v1beta1
kind: KubeletConfiguration
authentication:
  anonymous:
    enabled: false
  webhook:
    enabled: true
  x509:
    clientCAFile: /etc/kubernetes/pki/ca.crt
authorization:
  mode: Webhook
cgroupDriver: systemd
clusterDomain: cluster.local
clusterDNS:
  - 10.96.0.10
containerRuntimeEndpoint: unix:///run/containerd/containerd.sock
podCIDR: ${POD_CIDR}
resolvConf: /run/systemd/resolve/resolv.conf
tlsCertFile: /etc/kubernetes/pki/kubelet.crt
tlsPrivateKeyFile: /etc/kubernetes/pki/kubelet.key
KCFG

cat > /etc/systemd/system/kubelet.service <<UNIT
[Unit]
Description=Kubernetes Kubelet
After=containerd.service
Requires=containerd.service

[Service]
ExecStart=/usr/local/bin/kubelet \\
  --config=/var/lib/kubelet/kubelet-config.yaml \\
  --hostname-override=${NODE} \\
  --kubeconfig=/etc/kubernetes/kubelet.kubeconfig \\
  --node-ip=${NODE_IP} \\
  --register-node=true
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

cat > /var/lib/kube-proxy/kube-proxy-config.yaml <<'PCFG'
apiVersion: kubeproxy.config.k8s.io/v1alpha1
kind: KubeProxyConfiguration
clientConnection:
  kubeconfig: /etc/kubernetes/kube-proxy.kubeconfig
mode: iptables
clusterCIDR: 10.244.0.0/16
PCFG

cat > /etc/systemd/system/kube-proxy.service <<'UNIT'
[Unit]
Description=Kubernetes Kube Proxy
After=network-online.target

[Service]
ExecStart=/usr/local/bin/kube-proxy \
  --config=/var/lib/kube-proxy/kube-proxy-config.yaml
Restart=on-failure
RestartSec=3

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
EOF
}

echo "Distributing PKI, kubeconfigs, and systemd units to cp1, cp2, cp3"
configure_node "cp1" "${CP1_VM}" "${CP1_IP}" 1 &
C1=$!
configure_node "cp2" "${CP2_VM}" "${CP2_IP}" 2 &
C2=$!
configure_node "cp3" "${CP3_VM}" "${CP3_IP}" 3 &
C3=$!
wait "${C1}"
wait "${C2}"
wait "${C3}"

echo "Starting 3-node etcd cluster"
for vm in "${CP1_VM}" "${CP2_VM}" "${CP3_VM}"; do
  limactl shell "${vm}" -- sudo systemctl enable --now etcd --no-block >/dev/null 2>&1 &
done
wait

for _ in $(seq 1 30); do
  if limactl shell "${CP1_VM}" -- sudo ETCDCTL_API=3 /usr/local/bin/etcdctl \
    --endpoints="https://${CP1_IP}:2379,https://${CP2_IP}:2379,https://${CP3_IP}:2379" \
    --cacert=/etc/kubernetes/pki/etcd-ca.crt \
    --cert=/etc/kubernetes/pki/apiserver-etcd-client.crt \
    --key=/etc/kubernetes/pki/apiserver-etcd-client.key \
    endpoint health >/dev/null 2>&1; then
    break
  fi
  sleep 2
done

echo "Starting kube-apiserver, kube-controller-manager, kube-scheduler, kubelet, and kube-proxy on all 3 nodes"
for vm in "${CP1_VM}" "${CP2_VM}" "${CP3_VM}"; do
  limactl shell "${vm}" -- sudo systemctl enable --now \
    kube-apiserver kube-controller-manager kube-scheduler kubelet kube-proxy >/dev/null 2>&1 &
done
wait

echo "Waiting for host API endpoint https://127.0.0.1:${API_PORT}/readyz"
for _ in $(seq 1 45); do
  if kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" --request-timeout=5s get --raw /readyz >/dev/null 2>&1; then
    break
  fi
  sleep 2
done

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" --request-timeout=10s get --raw /readyz >/dev/null

echo "Applying kube-apiserver-to-kubelet RBAC"
kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" apply -f - <<'EOF' >/dev/null
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: system:kube-apiserver-to-kubelet
rules:
  - apiGroups: [""]
    resources:
      - nodes/proxy
      - nodes/stats
      - nodes/log
      - nodes/spec
      - nodes/metrics
    verbs: ["*"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: system:kube-apiserver-to-kubelet
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: system:kube-apiserver-to-kubelet
subjects:
  - apiGroup: rbac.authorization.k8s.io
    kind: User
    name: kube-apiserver-kubelet-client
EOF

echo "Waiting for all 3 nodes (cp1, cp2, cp3) to report Ready and default ServiceAccount to initialize"
for _ in $(seq 1 45); do
  ready_count="$(kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get nodes --no-headers 2>/dev/null | awk '$2 == "Ready" { c++ } END { print c + 0 }')"
  if [ "${ready_count}" -eq 3 ] && kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" -n default get serviceaccount default >/dev/null 2>&1; then
    break
  fi
  sleep 2
done

kubectl --kubeconfig "${DAYZERO_KUBECONFIG}" get nodes

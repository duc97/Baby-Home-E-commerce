#!/usr/bin/env bash
# K3 (docs/k8s-plan.html): a node of the 3-node kubeadm cluster, every node a control plane; README.md "Real cluster" has the order.
#   NODE_IPS="a b c" DATA_DISK=/dev/… node.sh prepare                every node, idempotent
#   VIP=… IFACE=… SIZE=large node.sh init                              node A, once
#   VIP=… IFACE=… SIZE=large|small JOIN_TOKEN=… CA_HASH=… CERT_KEY=… node.sh join    nodes B and C
#   AGE_RECIPIENT=age1… node.sh etcd-snapshot                          nhabe-etcd-snapshot.timer
set -euo pipefail
cd "$(dirname "$0")"
export K8S=1.37.4        # one minor per upgrade (K8)
POD_CIDR=10.244.0.0/16   # = platform/base/cilium-values.yaml ipam

prepare() {
  [[ $(hostname) == nhabe-[abc] ]] # kubelet-csr-approver's providerRegex (platform/prod)
  tailscale status >/dev/null      # SSH goes through Tailscale: the firewall below closes everything else
  swapoff -a && sed -i '/\sswap\s/s/^[^#]/#&/' /etc/fstab
  printf '%s\n' overlay br_netfilter >/etc/modules-load.d/k8s.conf && modprobe -a overlay br_netfilter
  echo 'net.ipv4.ip_forward = 1' >/etc/sysctl.d/k8s.conf && sysctl -q --system
  . /etc/os-release
  # containerd from Docker's repository: Kubernetes ≥ 1.36 needs containerd 2, newer than Ubuntu 24.04's
  curl -fsSLo /etc/apt/keyrings/docker.asc "https://download.docker.com/linux/ubuntu/gpg"
  curl -fsSLo /etc/apt/keyrings/k8s.asc "https://pkgs.k8s.io/core:/stable:/v${K8S%.*}/deb/Release.key"
  echo "deb [signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $VERSION_CODENAME stable" >/etc/apt/sources.list.d/docker.list
  echo "deb [signed-by=/etc/apt/keyrings/k8s.asc] https://pkgs.k8s.io/core:/stable:/v${K8S%.*}/deb/ /" >/etc/apt/sources.list.d/k8s.list
  apt-get update -q
  apt-get install -qy --allow-change-held-packages containerd.io chrony lvm2 age ufw gettext-base \
    kubelet="$K8S-1.1" kubeadm="$K8S-1.1" kubectl="$K8S-1.1"
  apt-mark hold containerd.io cri-tools kubelet kubeadm kubectl # upgraded on purpose, one node at a time (K8)
  containerd --version | grep -q ' v2\.'
  containerd config default | sed 's/SystemdCgroup = false/SystemdCgroup = true/' >/etc/containerd/config.toml
  grep -q 'SystemdCgroup = true' /etc/containerd/config.toml # fails if containerd's default config changed shape
  echo 'runtime-endpoint: unix:///run/containerd/containerd.sock' >/etc/crictl.yaml
  systemctl restart containerd && systemctl enable --now chrony # etcd and every raft (Vault, NATS, KRaft) need the clock
  # Routed (pod-to-pod) traffic is NetworkPolicy's; the node's own ports: the other nodes, pods (not sshd), the tailnet.
  ufw default deny incoming && ufw default allow routed
  ufw deny from "$POD_CIDR" to any port 22
  for src in ${NODE_IPS:?} "$POD_CIDR"; do ufw allow from "$src"; done
  ufw allow in on tailscale0 && ufw --force enable
  vgs nhabe &>/dev/null || vgcreate nhabe "${DATA_DISK:?}" # TopoLVM's volume group (platform/prod)
}

render() { envsubst '$K8S $VIP $IFACE $SIZE $PATCHES $KUBECONFIG_HOST $JOIN_TOKEN $CA_HASH $CERT_KEY' <"$1"; }

control_plane() {
  : "${VIP:?}" "${IFACE:?}"
  [[ ${SIZE:?} == @(large|small) ]]
  export PATCHES=$PWD/patches/$SIZE
  [[ -d $PATCHES ]] || PATCHES=$(mktemp -d) # large nodes: nothing to patch
}

init() {
  control_plane
  if [[ ! -f /etc/kubernetes/enc/config.yaml ]]; then # Secrets encrypted in etcd and in its snapshots
    install -d -m 700 /etc/kubernetes/enc
    (umask 077 && cat >/etc/kubernetes/enc/config.yaml <<EOF
apiVersion: apiserver.config.k8s.io/v1
kind: EncryptionConfiguration
resources:
  - resources: [secrets]
    providers: [{secretbox: {keys: [{name: k1, secret: $(head -c 32 /dev/urandom | base64)}]}}, {identity: {}}]
EOF
    )
  fi
  # kubeadm ≥ 1.29: admin.conf gets its rights only after init, so the VIP has to come up with super-admin.conf
  KUBECONFIG_HOST=/etc/kubernetes/super-admin.conf render kube-vip.yaml >/etc/kubernetes/manifests/kube-vip.yaml
  render kubeadm.yaml >/run/kubeadm.yaml
  kubeadm init --config /run/kubeadm.yaml --upload-certs
  KUBECONFIG_HOST=/etc/kubernetes/admin.conf render kube-vip.yaml >/etc/kubernetes/manifests/kube-vip.yaml
}

join() {
  control_plane
  : "${JOIN_TOKEN:?}" "${CA_HASH:?}" "${CERT_KEY:?}"
  test -f /etc/kubernetes/enc/config.yaml # copied from node A: the API server will not start without it
  trap 'rm -f /run/kubeadm-join.yaml' EXIT
  (umask 077 && render join.yaml >/run/kubeadm-join.yaml)
  kubeadm join --config /run/kubeadm-join.yaml
  KUBECONFIG_HOST=/etc/kubernetes/admin.conf render kube-vip.yaml >/etc/kubernetes/manifests/kube-vip.yaml
}

etcd_snapshot() {
  local dir=/var/backups/etcd snap=/var/lib/etcd/snapshot.db # /var/lib/etcd is the etcd pod's own hostPath
  age -r "${AGE_RECIPIENT:?}" </dev/null >/dev/null # a bad key fails here, before a plaintext copy exists
  trap 'rm -f "$snap"' EXIT
  crictl exec "$(crictl ps -q --name '^etcd$')" etcdctl --endpoints=https://127.0.0.1:2379 --cacert=/etc/kubernetes/pki/etcd/ca.crt \
    --cert=/etc/kubernetes/pki/etcd/healthcheck-client.crt --key=/etc/kubernetes/pki/etcd/healthcheck-client.key snapshot save "$snap"
  install -d -m 700 "$dir"
  age -r "$AGE_RECIPIENT" -o "$dir/etcd-$(date -u +%Y%m%dT%H%MZ).db.age" "$snap"
  ls -1t "$dir"/*.age | tail -n +15 | xargs -r rm --
  # shortcut: the 14 copies stay on this node (three nodes, three sets); push $dir to object storage once the R2/B2 account exists (K5).
}

case ${1:-} in
  prepare | init | join) "$1" ;;
  etcd-snapshot) etcd_snapshot ;;
  *) sed -n '2,6p' "$0" >&2 && exit 2 ;;
esac

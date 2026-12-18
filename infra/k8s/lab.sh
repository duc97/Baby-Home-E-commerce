#!/usr/bin/env bash
# The kind lab (docs/k8s-plan.html K2): the whole stack from clusters/lab with one command, rerunnable. Local only.
# Needs docker, kind, kubectl, helm, flux and go; the images built first as nhabe/<svc>:dev (bazel …:load, the Compose builds).
set -euo pipefail
cd "$(dirname "$0")"
reg=kind-registry

docker inspect "$reg" >/dev/null 2>&1 || docker run -d --restart=always --name "$reg" -p 127.0.0.1:5001:5000 registry:2
kind get clusters | grep -qx nhabe || kind create cluster --name nhabe --config clusters/lab/kind.yaml
docker network connect kind "$reg" 2>/dev/null || true # Flux reaches it as kind-registry:5000

# Flux's pods need a CNI: Cilium first, with the values the HelmRelease adopts it with.
helm upgrade --install cilium cilium --repo https://helm.cilium.io --version 1.20.5 -n kube-system \
  -f platform/base/cilium-values.yaml --wait
flux install

# The source: tracked and not-ignored files only (never .env or observability/secrets), so the lab runs the working tree.
src=$(mktemp -d); trap 'rm -r "$src"; kill "${pf:-}" 2>/dev/null || true' EXIT
(cd ../.. && git ls-files -co --exclude-standard infra/k8s infra/vault/templates infra/postgres/init | grep -vxFf <(git ls-files -d) | tar -cf - -T -) | tar -xf - -C "$src"
flux push artifact oci://127.0.0.1:5001/nhabe-infra:lab --path="$src" --source=local --revision="lab@sha1:$(git rev-parse HEAD)"

for svc in catalog user cart order payment content config notification tracking gateway storefront admin; do
  kind load docker-image "nhabe/$svc:dev" --name nhabe
done

kubectl apply -k clusters/lab
kubectl -n flux-system wait kustomization/platform --for=condition=Ready --timeout=15m
kubectl -n nhabe-lab wait job/pg-init --for=create --timeout=10m
kubectl -n nhabe-lab wait job/pg-init --for=condition=Complete --timeout=15m # creates vault_admin, which setup logs in as

kubectl -n vault port-forward svc/vault 8200:8200 >/dev/null & pf=$!
until docker run --rm --network host -e VAULT_ADDR=http://127.0.0.1:8200 hashicorp/vault:2.1.1 vault status >/dev/null 2>&1; do sleep 1; done
VAULT_K8S_NS=nhabe-lab VAULT_TOKEN=root ../scripts/vault.sh setup # dev mode's fixed root token
kubectl -n flux-system wait kustomization/apps --for=condition=Ready --timeout=20m # apps waits for its pods
echo "lab ready: kubectl -n envoy-gateway-system port-forward svc/edge 8080:80 (send CF-Connecting-IP: the edge refuses requests without it)"

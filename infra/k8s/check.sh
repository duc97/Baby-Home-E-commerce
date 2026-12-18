#!/usr/bin/env bash
# Static check of every overlay (docs/k8s-plan.html K2): kustomize build → kubeconform (strict; CRDs from the datree CRDs-catalog,
# those it lacks are reported as skipped).
set -euo pipefail
cd "$(dirname "$0")"
kustomize=(go run sigs.k8s.io/kustomize/kustomize/v5@v5.7.1)
kubeconform=(go run github.com/yannh/kubeconform/cmd/kubeconform@v0.7.0 -strict -summary -kubernetes-version 1.33.0 -ignore-missing-schemas
  -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json')
out=$(mktemp -d); trap 'rm -r "$out"' EXIT; chmod 755 "$out" # kyverno's container user reads it
for overlay in $(find apps data platform policies clusters edge monitoring -name kustomization.yaml -not -path '*/base/*' -not -path '*/components/*' -printf '%h\n' | sort); do
  echo "== $overlay"
  # LoadRestrictionsNone: the Vault templates and Postgres init scripts live outside infra/k8s, shared with Compose; Flux builds the same way.
  "${kustomize[@]}" build --load-restrictor LoadRestrictionsNone "$overlay" | tee "$out/${overlay//\//_}.yaml" | "${kubeconform[@]}" -
done
echo "== kyverno policies"
# The nhabe-* namespaces. apps/{staging,prod} join once CI pins their images by digest (K0): untagged today, the policy rejects them.
args=(); for f in "$out"/apps_lab*.yaml "$out"/data_{lab,staging,prod}.yaml; do args+=(--resource "/r/${f##*/}"); done
docker run --rm -v "$PWD/policies:/policies:ro" -v "$out:/r:ro" ghcr.io/kyverno/kyverno-cli:v1.20.0 apply /policies/policies.yaml "${args[@]}"

# infra/k8s

Kubernetes manifests for Nhà Bé, built step by step from [docs/k8s-plan.html](../../docs/k8s-plan.html). Status: **K2** — the whole
stack described here and statically checked; not yet run on a cluster.

```
clusters/lab/                Flux entry point of the kind lab: namespaces + Kustomizations platform → kafka, data → migrations → apps
platform/{base,lab}/         HelmReleases: Cilium, CNPG, Strimzi, Vault (lab: dev mode), Kyverno, Envoy Gateway
policies/                    Kyverno ValidatingPolicy: memory request + limit, no untagged/latest image in nhabe-*
data/base/                   per environment: Postgres (CNPG `pg` + pg-init Job re-running infra/postgres/init), NATS, cache, Unleash
data/{lab,staging,prod}/     namespace; lab/staging: one instance each
data/kafka, data/kafka-lab   the cluster's one Kafka (Strimzi, namespace kafka): 3 nodes / 1 on kind
apps/components/workload/    every Deployment / Job: PSA-restricted hardening, rollout, spread, preStop
apps/components/go-service/  + for Go: distroless user, Vault Agent, ops-port probes
apps/base/services/          one file per Go service (SA, Deployment, Service, PDB, HPA) + the shared env ConfigMap and Vault templates
apps/base/web/               storefront (HPA), admin, media (one replica, RWO volume, Recreate)
apps/base/network/           default-deny + the paths the Compose networks allowed (Cilium; user → Turnstile by FQDN)
apps/base/migrations/        the <svc>-migrate Jobs: a separate Flux Kustomization that the services depend on
apps/{lab,staging,prod}/     namespace, replicas, quota, images; each with migrations/ for Flux to apply first
check.sh                     kustomize build → kubeconform (CRDs-catalog) → kyverno apply (also run by .githooks/pre-commit)
lab.sh                       the kind lab in one command
```

- Lab: build the images (`nhabe/<svc>:dev`), then `infra/k8s/lab.sh`. It installs Cilium, then Flux, pushes the working tree
  (tracked and unignored files only) to a registry on 127.0.0.1:5001, applies `clusters/lab`, and runs
  `VAULT_K8S_NS=nhabe-lab infra/scripts/vault.sh setup` against Vault's dev mode.
- Secrets: the Vault Agent Injector renders `/vault/secrets/*` from the same `infra/vault/templates/*.ctmpl` that Compose uses.
  Each Deployment and Job has its own ServiceAccount and Vault role (`<svc>`, `<svc>-migrate`, Kubernetes auth, audience `vault`).
  Unleash's database login is CNPG's (`pg-app`), not Vault's.
- Shared settings live in the `nhabe-env` ConfigMap; each service reads them under its own prefix (`envFrom: prefix: CATALOG_`).
- `nhabe.example` (nhabe-env in apps/base/services, staging overlay) is a placeholder until the domain is chosen.

Not here yet:
- `clusters/prod` (GitRepository, SOPS), PSA labels on the platform namespaces, observability, cert-manager, KEDA, kured, PriorityClasses (K4/K6).
- The edge (Gateway + routes + §6.4 hardening, K4); PgBouncer, synchronous replication, backups, NATS stream replicas 3, the external Kafka listener (K5).
- Image digests and cosign checks (needs CI, K0). Until then apps/{staging,prod} fail the image policy and check.sh leaves them out of it.
- Staging next to prod on one cluster shares one Vault, but the templates read fixed paths (`database/creds/<svc>-app`, `secret/data/<svc>`):
  staging needs its own mounts before K6.
- user, payment and notification still refuse ENV other than dev until their real providers exist (B7.2/B8.2).

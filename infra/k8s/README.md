# infra/k8s

Kubernetes manifests for Nhà Bé, built step by step from [docs/k8s-plan.html](../../docs/k8s-plan.html). Status: **K2**, and the code of K3–K7 (below) — the
whole stack described here and statically checked; not yet run on a cluster.

```
clusters/lab/                Flux entry point of the kind lab: namespaces + Kustomizations platform → edge, kafka, data → migrations → apps
clusters/prod/               the real cluster from git: namespaces + PSA, Vault snapshot CronJob, Flux (+ nhabe-staging since K6); sops/ = bootstrap Secrets
platform/{base,lab}/         HelmReleases: Cilium, CNPG, Strimzi, Vault (lab: dev mode), Kyverno, Envoy Gateway, KEDA; PriorityClasses
policies/                    Kyverno: memory request + limit, no untagged/latest image in nhabe-*; cosign signatures (Audit until CI signs)
edge/base/                   Envoy Gateway: GatewayClass, EnvoyProxy (ClusterIP, 2 replicas), Gateway, §6.4 hardening (ClientTrafficPolicy)
edge/prod/                   + cloudflared (Cloudflare Tunnel, 2 replicas): the only way in
apps/base/routes/            HTTPRoutes + per-route limits, timeouts and retries, ported from infra/envoy/envoy.yaml
monitoring/                  VictoriaMetrics stack (vmalert on infra/observability/rules.yml, Alertmanager ×2, VictoriaLogs), Tempo
data/base/                   per environment: Postgres (CNPG `pg` + pg-init Job re-running infra/postgres/init), NATS, cache, Unleash
data/{lab,staging,prod}/     namespace; lab/staging: one instance each (data/single); staging: its own Vault; prod: backups
data/kafka, data/kafka-lab   prod's Kafka (Strimzi, namespace kafka): 3 nodes / 1 on kind
data/kafka-staging           staging's own Kafka (namespace kafka-staging, one node): staging events never reach the AI side
apps/components/workload/    every Deployment / Job: PSA-restricted hardening, rollout, spread, preStop
apps/components/go-service/  + for Go: distroless user, Vault Agent, ops-port probes
apps/base/services/          one file per Go service (SA, Deployment, Service, PDB, HPA) + the shared env ConfigMap and Vault templates
apps/base/web/               storefront (HPA), admin, media (one replica, RWO volume, Recreate)
apps/base/network/           default-deny + the paths the Compose networks allowed (Cilium; user → Turnstile by FQDN)
apps/base/migrations/        the <svc>-migrate Jobs: a separate Flux Kustomization that the services depend on
apps/{lab,staging,prod}/     namespace, replicas, quota, images; each with migrations/ for Flux to apply first
check.sh                     kustomize build → kubeconform (CRDs-catalog) → kyverno apply (also run by .githooks/pre-commit)
lab.sh                       the kind lab in one command
cutover.sh                   Compose's Postgres into a cluster's CNPG: dump/restore + row count and hash per table (K7)
platform/prod/               + for the kubeadm nodes: kubelet-csr-approver, TopoLVM, kured (held off while an alert fires); Kyverno ×3;
                             cert-manager + CNPG's Barman Cloud plugin (Postgres backups, data/prod)
node/                        K3 on the nodes themselves: node.sh (prepare, kubeadm init/join, etcd snapshot), kubeadm and kube-vip config
```

- Lab: build the images (`nhabe/<svc>:dev`), then `infra/k8s/lab.sh`. It installs Cilium, then Flux, pushes the working tree
  (tracked and unignored files only) to a registry on 127.0.0.1:5001, applies `clusters/lab`, and runs
  `VAULT_K8S_NS=nhabe-lab infra/scripts/vault.sh setup` against Vault's dev mode.
- Secrets: the Vault Agent Injector renders `/vault/secrets/*` from the same `infra/vault/templates/*.ctmpl` that Compose uses.
  Each Deployment and Job has its own ServiceAccount and Vault role (`<svc>`, `<svc>-migrate`, Kubernetes auth, audience `vault`).
  Unleash's database login is CNPG's (`pg-app`), not Vault's.
- Shared settings live in the `nhabe-env` ConfigMap; each service reads them under its own prefix (`envFrom: prefix: CATALOG_`).
- `nhabe.example` (nhabe-env in apps/base/services, staging overlay) is a placeholder until the domain is chosen.

## Real cluster (K3)

Three nodes on one LAN, hostnames `nhabe-a`, `nhabe-b` (16 GB, `SIZE=large`) and `nhabe-c` (10 GB, `SIZE=small`), Ubuntu 24.04,
every node a control plane. `node/` holds what runs on the nodes; `platform/prod` what runs in the cluster.

1. Each node: Tailscale up (SSH goes only through it once the firewall is on; the tailnet ACL must keep the node ports to the
   admins), the repo at `/opt/nhabe`, a separate XFS disk mounted at `/var/lib/etcd` (ext4's lost+found fails kubeadm's preflight),
   then `NODE_IPS="<a> <b> <c>" DATA_DISK=/dev/<data disk> node/node.sh prepare`.
2. A: `VIP=<free LAN address> IFACE=<LAN interface> SIZE=large node/node.sh init`. Copy `/etc/kubernetes/enc/config.yaml` to the
   same path on B and C (mode 600) and keep a copy off the cluster: without it neither Secrets nor etcd snapshots can be read.
3. A: `kubeadm token create --print-join-command` (token and CA hash) and `kubeadm init phase upload-certs --upload-certs`
   (certificate key, valid 2 h). Then B and C: `VIP=… IFACE=… SIZE=… JOIN_TOKEN=… CA_HASH=sha256:… CERT_KEY=… node/node.sh join`,
   typed with a leading space so the secrets stay out of the shell history.
4. Cilium as in lab.sh (`helm upgrade --install cilium … -f platform/base/cilium-values.yaml`), then GitOps (below).
5. Each node: copy `node/nhabe-etcd-snapshot.{service,timer}` to `/etc/systemd/system/`, set `AGE_RECIPIENT` in the service,
   `systemctl enable --now nhabe-etcd-snapshot.timer`.

Done when (k8s-plan K3): `cilium status` and `cilium connectivity test` pass; with one node powered off, `kubectl` still answers
through the VIP and `etcdctl endpoint health --cluster` shows 2/3; `cilium encrypt status` shows WireGuard on all three; a Secret
read straight from etcd starts with `k8s:enc:secretbox`; an etcd snapshot restored on a test cluster (write the steps down here);
the real per-node RAM measured into k8s-plan §1.3.

Runbook: `kubeadm certs check-expiration` (certificates live one year, renewed by `kubeadm upgrade`). Upgrades go one node at a
time, and node C's `kubeadm upgrade node` takes `--patches /opt/nhabe/infra/k8s/node/patches/small`, or its kubelet loses the
smaller reservation. Bump `K8S` in `node/node.sh`, `kubernetesVersion` in `node/kubeadm.yaml` and the apt repository together.

## GitOps (K4)

From here nobody applies to the cluster by hand: Flux reads `main` (`clusters/prod/flux.yaml`). Bootstrap once, from an admin machine:

1. `flux install`.
2. A read-only deploy key on the GitHub repository, then
   `flux create secret git nhabe-git --url=ssh://git@github.com/duc97/Baby-Home-E-commerce --private-key-file=<key>` (it adds known_hosts).
3. An age key for the cluster: `age-keygen -o cluster.agekey`; keep it off the cluster with the unseal keys, then
   `kubectl -n flux-system create secret generic sops-age --from-file=age.agekey=cluster.agekey`.
4. The Secrets that must exist before Vault, written as plain Secret manifests, encrypted with
   `sops -e --age <public key> --encrypted-regex '^(data|stringData)$' -i <file>.sops.yaml` and listed in `clusters/prod/sops/`:
   `cloudflared/cloudflared` (key `token`, the tunnel token), `observability/alertmanager` (`telegram_bot_token`, `heartbeat_url`)
   and `nhabe-prod/pg-backup` (`ACCESS_KEY_ID`, `ACCESS_SECRET_KEY`: a key for the Postgres backup bucket only).
   Set the Telegram `chat_id` in `infra/observability/alertmanager.yml`.
5. `kubectl apply -k clusters/prod`. Layers: cluster → platform → policies, edge, monitoring (sops first for the last two).
6. Vault: init and unseal (below), then `VAULT_K8S_NS=nhabe-prod infra/scripts/vault.sh setup` through a port-forward; it also writes
   `envoy-gateway-system/edge-secret` and the `vault-backup` role (staging's setup writes `edge-secret-staging`: one Envoy, a
   secret per environment, each from its own Vault).

Edge: the Cloudflare tunnel's public hostname points at `http://edge.envoy-gateway-system`. The Gateway refuses a request without
`CF-Connecting-IP` (only cloudflared can reach it), so on the lab send one: `curl -H 'CF-Connecting-IP: 198.51.100.7' localhost:8080/vi`.
`staging.nhabe.example` (to `http://edge.envoy-gateway-system:8080`) goes through the same tunnel behind a Cloudflare Access policy (the team only): staging is never public.

Vault: `vault operator init -key-shares=3 -key-threshold=2` once; the three unseal keys go to three people, off the cluster (never in
a Secret: whoever reads etcd would open Vault), the root token is revoked after `vault.sh setup`. Every Vault pod restart leaves it
sealed: two key holders run `vault operator unseal` in it. kured does not reboot while `VaultPodNotReady` fires, so one sealed pod
never becomes two; the PDB lets one Vault pod go at a time. Cold start (all three lost power, so the nodes need a UPS): unseal all
three pods, each with two keys. Snapshots: daily to the `vault-backup` PVC (`clusters/prod/vault-backup.yaml`); restore into a new
Vault with `vault operator raft snapshot restore -force <file>` and the same unseal keys.

Done when (k8s-plan K4): a platform Deployment deleted by hand is back within 10 minutes; an unsigned `ghcr.io/duc97/*` image shows
in Kyverno's policy report (Audit; Deny once CI signs); a restarted Vault pod is unsealed with 2 of 3 keys and no service loses its
credentials; a snapshot restored into Vault on kind reads back a value and a dynamic Postgres login; `edge-test.sh` passes through
the Gateway.

## Stateful data (K5)

- Postgres: 2 instances on two nodes, synchronous with `dataDurability: preferred` (a commit waits for the replica; with the replica
  gone, writes go on). A drain needs no hand step: CNPG switches the primary over as soon as its node is cordoned.
- Backups (prod): WAL continuously + a nightly base backup through the Barman Cloud plugin, kept 7 days (`data/prod/backup.yaml`).
  Set the bucket and endpoint there once the R2/B2 account exists. Restore drill (PITR): a new Cluster with
  `bootstrap.recovery: {source: origin, recoveryTarget: {targetTime: "<UTC time>"}}`, `externalClusters: [{name: origin, plugin:
  {name: barman-cloud.cloudnative-pg.io, parameters: {barmanObjectName: pg-backup, serverName: pg}}}]`, then compare row counts.
  The restored cluster archives under a new `serverName` (e.g. `pg-r1` in its plugin parameters): barman refuses a used one.
- A node lost for good: its instance stays Pending (its volume is on that node). `kubectl cnpg destroy pg <instance>` drops the
  pod and its PVC; CNPG rebuilds the replica on a live node. Until then the cluster runs on one copy.
- NATS 3 nodes, every stream 3 copies (`NATS_STREAM_REPLICAS`, read by go-common/natsjs; an existing stream is raised in place
  at the next service start). Kafka 3 nodes (RF 3, min ISR 2, `KAFKA_REPLICATION=3`), cache with its password from Vault, Unleash's database
  on CNPG: already in `data/` since K2.

Done when (k8s-plan K5): the primary pod deleted during a k6 checkout run: the replica takes over in < 30 s and every order the
shoppers were told succeeded is in the database; a PITR restore matches; a NATS pod deleted while events flow loses none; one
Kafka broker stopped: tracking's producer keeps writing; kured reboots node A during a k6 run: switchover first, no order lost.

## Apps on staging (K6)

Flux runs `kafka-staging`, then `data-staging` → `migrations-staging` → `apps-staging` (clusters/prod/flux.yaml). Staging has its own
Vault (data/staging/vault.yaml, ns vault-staging; its pods pick it with `vault.hashicorp.com/service`): init and unseal it like
prod's, port-forward `svc/vault-staging` to 8200, then `VAULT_K8S_NS=nhabe-staging infra/scripts/vault.sh setup`.

- Replicas: gateway, catalog, storefront by HPA (2–6, CPU 70%; one on staging, its quota holds one of each); user, cart, order,
  payment 2 in prod; notification by KEDA on its two NATS consumers' backlog (1–3, `lagThreshold` 100); a PDB on each.
  The operators whose webhook or failover the rest depends on (Kyverno admission, Vault injector, CNPG) are system-cluster-critical.
- Priority, high to low (platform/base/priority.yaml): nhabe-data (CNPG, Vault, NATS, Kafka: local volumes, an evicted one cannot
  move) · nhabe-critical (checkout's services, Envoy, cloudflared, Alertmanager) · nhabe-standard (default) · nhabe-batch
  (tracking, observability) · nhabe-staging. The last two never evict others.
- HTTP/2 between services: a Service balances connections, not calls, so every server ends a connection after 10 s with a
  graceful GOAWAY (`go-common/server`, gRPC's MaxConnectionAge, 10 s); the client reconnects, possibly to a new pod. It spreads
  calls over time, not per call: the 33% ± 10% check holds over a test window, not at every instant. Cilium's per-request
  `lb-l7` was left out: beta, and it sends calls through cilium-envoy, which the NetworkPolicies were not written for.
- Migrations: one Job per service, recreated by Flux (`force: true`) when its image changes, before the apps roll.
- Separate from prod: namespace, Postgres/NATS/cache/Unleash, Vault, Kafka (`kafka-staging`), edge secret
  (`edge-secret-staging`), Gateway listener (each namespace only on its own host), no customer data. Shared, by design: the nodes,
  operators, Envoy pods and tunnel, monitoring: series carry `deployment_environment_name` and the alerts skip staging's (one
  `extra_filters` per rule group); staging's listener has its own port, so the edge SLO counts prod only. Staging's
  load tests (k6) still run through the shared Envoy pods and cloudflared: watch their memory, an OOM there is prod's 5xx too.
- `ENV=staging` is not dev: user (`USER_OTP_SENDER=log`), payment (`PAYMENT_SANDBOX`) and notification refuse to start there,
  as in prod. So staging stays down until the real ZNS/SMS, VNPay sandbox and message sender are built; never loosen the dev guards.

Done when (k8s-plan K6): checkout-e2e-plan passes on staging; 3 catalog pods under load get 33% ± 10% of calls each; a gateway
rolling deploy at 200 req/s gives no 5xx; the B11 load test scales the HPAs up and back; Hubble shows no flow outside §9.1.

## Cutover to production (K7)

Compose stays the source of truth until step 6. Rehearse steps 1–5 on staging first, from a dev Compose filled by the dev seeds
(`backend/tools/catalogseed`, `contentseed`, a few test orders), never from production's: no customer data goes into staging
(`cutover.sh nhabe-staging`, with `flux suspend kustomization apps-staging` and its Deployments scaled to 0 during the restore).
Everything is run by the operator.

| # | Command | Check | Way back |
|---|---|---|---|
| 0 | Days before: data-prod syncs; unseal Vault; `VAULT_K8S_NS=nhabe-prod infra/scripts/vault.sh copy-kv` (Compose's JWT/OTP/CSRF keys, tracking's pseudonym key, Unleash's token: the restored data needs the same), then `... vault.sh setup`; set the backup bucket (K5) | `kubectl -n nhabe-prod wait job/pg-init --for=condition=complete`; first base backup in the bucket | nothing changed yet |
| 1 | On the Compose machine: `MAINTENANCE=1 docker compose up -d envoy` | the site answers the 503 page | `docker compose up -d envoy` |
| 2 | `docker compose stop` every app service (Postgres, NATS, Vault keep running) | no app container up | `docker compose up -d` |
| 3 | `kubectl -n nhabe-prod scale deploy/unleash --replicas=0`; `infra/k8s/cutover.sh nhabe-prod` | refuses while a NATS consumer or an outbox still holds an event (then start the apps again for a while: a `user.deleted` waits up to ~15 min in cart); ends with every database `same` | as 2 (the cluster has no traffic yet) |
| 4 | `kubectl -n nhabe-prod scale deploy/unleash --replicas=1`; add `cutover.yaml` to `clusters/prod/kustomization.yaml`, push | `flux get kustomizations`: migrations-prod (no-op: the goose table came with the dump), apps-prod Ready | revert the commit, as 2 |
| 5 | `kubectl -n nhabe-prod exec deploy/user -c app -- /app/server -republish-consents` | tracking's consent table fills (until then behaviour events are dropped as unconsented: the safe side) | as 4 |
| 6 | Cloudflare: the public hostname goes to the cluster's tunnel; checkout-e2e-plan on the real host | Envoy access log, SLO dashboard | point it back + as 2, only until the first write (an order, a sign-up, a consent, a deletion): after that the cluster holds what Compose does not, and going back needs a reverse dump |

Not carried over: Kafka (`catalog-items.v1` and `user-profile.v1` fill again from the daily jobs of catalog and user) and the
cache (staff sign in again; rate limits start fresh). Compose stays stopped but intact (volumes, Postgres) for 1–2 weeks, then goes.

Done when (k8s-plan K7): 7 days of real traffic with no burn-rate alert; the first prod backup restored (the PITR drill in K5).

Not here yet:
- PgBouncer, until measurements show Postgres short of connections (`max_connections` 100): it needs a direct URL
  for the outbox relay's and goose's advisory locks. The external Kafka listener waits for the AI side's contract. Off-site copies of Postgres and
  Vault backups wait for an R2/B2 bucket.
- `EventsParked`, `OutboxStuck` and `NotificationsDead` (shared rules.yml) stay silent on the cluster: `host-metrics.sh` writes their
  series in Compose only. `rules-compose.yml` (pgBackRest, containers, host) stays Compose-only. Grafana has no VictoriaLogs/Tempo datasource yet.
- Image digests and cosign checks (needs CI, K0). Until then apps/{staging,prod} fail the image policy and check.sh leaves them out of it;
  a digest-only rule for staging/prod waits too (the Vault agent, CNPG and NATS images are tags today).
- user, payment and notification still refuse ENV other than dev until their real providers exist (B7.2/B8.2).

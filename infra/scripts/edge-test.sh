#!/usr/bin/env bash
# B9.3: what docs/backend-plan.html §6.4 says the edge does, shown against the real infra/envoy/envoy.yaml and a stand-in gateway
# (infra/envoy/test/fake-gateway.py) on a throwaway network. Needs only Docker; touches no compose stack. About two minutes.
#   infra/scripts/edge-test.sh
set -uo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENVOY_IMAGE="${ENVOY_IMAGE:-envoyproxy/envoy:v1.37.11}"
PY_IMAGE="python:3.12-alpine"
CURL_IMAGE="curlimages/curl:8.11.1"
NET="nhabe-edge-test"
SECRET="test-edge-secret"
fails=0

TMP=
cleanup() {
  docker rm -f "$NET-envoy" "$NET-envoy2" "$NET-envoy3" "$NET-gw" "$NET-gw2" "$NET-sf" "$NET-adm" "$NET-trk" "$NET-cfg" >/dev/null 2>&1
  docker network rm "$NET" >/dev/null 2>&1
  [[ -z "$TMP" ]] || { rm -f "$TMP/secret" "$TMP/empty" "$TMP/overload.yaml"; rmdir "$TMP" 2>/dev/null; }
}
trap cleanup EXIT
cleanup # what an aborted earlier run left behind
TMP="$(mktemp -d)"
docker network create "$NET" >/dev/null

gateway() { # <container> : a stand-in gateway answering as the network alias `gateway`
  docker run -d --name "$1" --network "$NET" --network-alias gateway -e STAFF_PORT=8082 -e WHO=gateway -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
storefront() { # <container> : the same stand-in as the network alias `storefront` on :3000
  docker run -d --name "$1" --network "$NET" --network-alias storefront -e API_PORT=3000 -e WHO=storefront -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
# Envoy as compose runs it: same user, read-only root, no capabilities, memory limit and entrypoint (keep in step with docker-compose.yml);
# the secret is a file the entrypoint exports, as the Vault Agent's would be.
ENTRY='EDGE_SECRET=$(head -1 /run/secrets/envoy/edge_secret); [ -n "$EDGE_SECRET" ] || { echo "empty X-Edge-Secret" >&2; exit 1; }; export EDGE_SECRET; exec envoy -c /etc/envoy/envoy.yaml'
admin() { # <container> : the same stand-in as the network alias `admin` on :3000 (the staff app)
  docker run -d --name "$1" --network "$NET" --network-alias admin -e API_PORT=3000 -e WHO=admin -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
media() { # <container> : the same stand-in as the network alias `media` on :8080 (the image files)
  docker run -d --name "$1" --network "$NET" --network-alias media -e API_PORT=8080 -e WHO=media -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
tracking() { # <container> : the same stand-in as the network alias `tracking` on :8080 (the browser events)
  docker run -d --name "$1" --network "$NET" --network-alias tracking -e API_PORT=8080 -e WHO=tracking -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
config() { # <container> : the same stand-in as the network alias `config` on :8081 (the devices' listener)
  docker run -d --name "$1" --network "$NET" --network-alias config -e API_PORT=8081 -e WHO=config -v "$INFRA/envoy/test/fake-gateway.py:/fake.py:ro" "$PY_IMAGE" python /fake.py >/dev/null
}
envoy() { # <container> <config> [secret file]
  docker run -d --name "$1" --network "$NET" --user 101:101 --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges:true \
    -m 192m --pids-limit 256 -v "$2:/etc/envoy/envoy.yaml:ro" -v "${3:-$TMP/secret}:/run/secrets/envoy/edge_secret:ro" \
    --entrypoint sh "$ENVOY_IMAGE" -c "$ENTRY" >/dev/null
}
printf '%s\n' "$SECRET" >"$TMP/secret"; : >"$TMP/empty"
chmod 755 "$TMP"; chmod 644 "$TMP/secret" "$TMP/empty"
# Clients share Envoy's network namespace: its loopback-only admin is theirs too.
curl_in() { docker run --rm --network "container:$NET-envoy" "$CURL_IMAGE" -s "$@"; }
stat() { curl_in http://127.0.0.1:9901/stats | awk -F': ' -v k="$1" '$1 == k {print $2}'; }
check() { # <name> <condition exit code>
  if [[ "$2" == 0 ]]; then echo "ok    $1"; else echo "FAIL  $1"; fails=$((fails + 1)); fi
}
waitfor() { local i; for i in $(seq 1 "$2"); do eval "$1" && return 0; sleep 1; done; return 1; }

for files in "-f docker-compose.yml" "-f docker-compose.yml -f docker-compose.dev.yml"; do # a typo in a compose file or an override must not wait for the next deploy
  # shellcheck disable=SC2086
  (cd "$INFRA" && COMPOSE_FILE= docker compose $files config -q 2>&1); check "docker compose $files parses without profiles" $?
done

envoy "$NET-envoy3" "$INFRA/envoy/envoy.yaml" "$TMP/empty"
sleep 4
[[ "$(docker inspect -f '{{.State.ExitCode}}' "$NET-envoy3")" == 1 ]]; check "Envoy refuses to start with an empty X-Edge-Secret" $?
docker rm -f "$NET-envoy3" >/dev/null

gateway "$NET-gw"
storefront "$NET-sf"
admin "$NET-adm"
media "$NET-media"
tracking "$NET-trk"
config "$NET-cfg"
envoy "$NET-envoy" "$INFRA/envoy/envoy.yaml"
waitfor '[[ "$(stat cluster.gateway.membership_healthy)" == 1 ]]' 40
check "Envoy marks the gateway healthy through its ops port /readyz" $?
waitfor '[[ "$(stat cluster.storefront.membership_healthy)" == 1 ]]' 40
check "Envoy marks the storefront healthy through /healthz" $?
waitfor '[[ "$(stat cluster.config.membership_healthy)" == 1 ]]' 40
check "Envoy marks config healthy through its ops port /readyz" $?
waitfor '[[ "$(stat cluster.staff_api.membership_healthy)" == 1 && "$(stat cluster.admin.membership_healthy)" == 1 && "$(stat cluster.media.membership_healthy)" == 1 ]]' 40
check "Envoy marks the staff-api (gateway :8082), the admin app and the image server healthy" $?

# --- headers and IP ---
body=$(curl_in -H 'X-Edge-Secret: evil' -H 'CF-Connecting-IP: 198.51.100.7' http://127.0.0.1:8080/api/graphql)
[[ "$body" == *'"x-edge-secret": "'$SECRET'"'* ]]; check "a client's own X-Edge-Secret is replaced by the real one" $?
[[ "$body" == *'"cf-connecting-ip": "198.51.100.7"'* ]]; check "the shopper's address (CF-Connecting-IP) reaches the gateway" $?

# --- routing and path normalisation ---
code() { curl_in -o /dev/null -w '%{http_code}' "$@"; }
[[ "$(curl_in http://127.0.0.1:8080/api//graphql)" == *'"path": "/api/graphql"'* ]]; check "// is merged: the gateway sees /api/graphql" $?
[[ "$(code 'http://127.0.0.1:8080/api/v1%2Fwebhooks/x')" == 400 ]]; check "%2F in the path is refused (400), not routed" $?
# The storefront route adds no X-Edge-Secret, the gateway routes do: its absence says which one answered.
sf() { [[ "$1" == *"\"path\": \"$2\""* && "$1" != *x-edge-secret* ]]; }
sf "$(curl_in --path-as-is http://127.0.0.1:8080/api/../etc)" /etc; check "/api/../etc is normalised to /etc: the storefront, not the gateway" $?
sf "$(curl_in http://127.0.0.1:8080/apix)" /apix; check "/apix is not /api: the storefront" $?
body=$(curl_in -H 'X-Edge-Secret: evil' -H 'CF-Connecting-IP: 198.51.100.7' http://127.0.0.1:8080/vi)
sf "$body" /vi; check "everything else goes to the storefront, without a client's X-Edge-Secret" $?
[[ "$body" == *'"cf-connecting-ip": "198.51.100.7"'* ]]; check "the shopper's address (CF-Connecting-IP) reaches the storefront" $?
# /admin/api is the gateway's staff-api (with the edge secret), the rest of /admin is the staff app (without it); /administrator is neither.
body=$(curl_in -H 'X-Edge-Secret: evil' -H 'CF-Connecting-IP: 198.51.100.7' http://127.0.0.1:8080/admin/api/v1/auth/begin)
[[ "$body" == *'"who": "staff"'* && "$body" == *'"x-edge-secret": "'$SECRET'"'* && "$body" == *'"cf-connecting-ip": "198.51.100.7"'* ]]; check "/admin/api/* reaches the staff-api with the real edge secret and the shopper's address" $?
body=$(curl_in -H 'X-Edge-Secret: evil' http://127.0.0.1:8080/admin/vi/sign-in)
[[ "$body" == *'"who": "admin"'* && "$body" != *x-edge-secret* ]]; check "/admin/* reaches the staff app, without a client's X-Edge-Secret" $?
body=$(curl_in -H 'X-Edge-Secret: evil' http://127.0.0.1:8080/media/products/p1/a.jpg)
[[ "$body" == *'"who": "media"'* && "$body" == *'"path": "/media/products/p1/a.jpg"'* && "$body" != *x-edge-secret* ]]; check "/media/* reaches the image server, without a client's X-Edge-Secret" $?
body=$(curl_in -X POST -H 'X-Edge-Secret: evil' http://127.0.0.1:8080/api/v1/events)
[[ "$body" == *'"who": "tracking"'* && "$body" != *x-edge-secret* ]]; check "/api/v1/events reaches tracking, not the gateway, without a client's X-Edge-Secret" $?
# The devices' config API: its own listener on config, device procedures only, the device's credential kept, the edge secret not.
body=$(curl_in -X POST -H 'Authorization: Bearer t' -H 'X-Device-Id: cam-1' -H 'X-Edge-Secret: evil' http://127.0.0.1:8080/config.v1.ConfigDeviceService/GetHead)
[[ "$body" == *'"who": "config"'* && "$body" == *'"authorization": "Bearer t"'* && "$body" == *'"x-device-id": "cam-1"'* && "$body" != *x-edge-secret* ]]; check "a device procedure reaches config with the device's credential and without a client's X-Edge-Secret" $?
[[ "$(curl_in -X POST http://127.0.0.1:8080/config.v1.ConfigAdminService/PutConfig)" != *'"who": "config"'* ]]; check "an admin procedure never reaches config from the edge" $?
[[ "$(curl_in http://127.0.0.1:8080/config.v1.ConfigDeviceService/GetHead)" != *'"who": "config"'* ]]; check "a GET on a device procedure is not routed to config" $?
[[ "$(curl_in http://127.0.0.1:8080/api/v1/events/x)" == *'"who": "gateway"'* ]]; check "/api/v1/events/x is not the events route: the gateway" $?
[[ "$(curl_in http://127.0.0.1:8080/mediafiles)" == *'"who": "storefront"'* ]]; check "/mediafiles is not /media: the storefront" $?
[[ "$(curl_in http://127.0.0.1:8080/administrator)" == *'"who": "storefront"'* ]]; check "/administrator is not /admin: the storefront" $?
# Browser hardening headers on pages (docs/admin-security-plan.html P1): added by Envoy; no service worker.
for path in / /vi/account /admin/vi; do
  hdrs=$(curl_in -D - -o /dev/null "http://127.0.0.1:8080$path" | tr -d '\r' | tr 'A-Z' 'a-z')
  [[ "$hdrs" == *'x-content-type-options: nosniff'* && "$hdrs" == *'referrer-policy: strict-origin-when-cross-origin'* && "$hdrs" == *'permissions-policy: camera=()'* && "$hdrs" == *'cross-origin-opener-policy: same-origin'* ]]; check "$path carries the browser hardening headers" $?
done
[[ "$(code -H 'Service-Worker: script' http://127.0.0.1:8080/sw.js)" == 403 ]]; check "a service worker script request is refused" $?
[[ "$(code -H 'X_Forwarded_For: 1' http://127.0.0.1:8080/api/x)" == 400 ]]; check "a header with an underscore is refused" $?
[[ "$(code -H "X-Big: $(head -c 40000 /dev/zero | tr '\0' a)" http://127.0.0.1:8080/api/x)" == 431 ]]; check "a header over 32 KiB is refused" $?

# --- the metrics listener exposes the stats and nothing else of the admin ---
[[ "$(code http://127.0.0.1:9902/stats/prometheus)" == 200 && "$(code http://127.0.0.1:9902/config_dump)" == 404 ]]; check "port 9902 serves /stats/prometheus only" $?
docker run --rm --network "$NET" "$CURL_IMAGE" -s -o /dev/null --max-time 3 "http://$NET-envoy:9901/stats"
[[ $? != 0 ]]; check "the admin port is not reachable from another container" $?

# --- rate limit: per client IP, webhook exempt, blocked requests never reach the gateway ---
codes=$(curl_in -o /dev/null -w '%{http_code}\n' -H 'CF-Connecting-IP: 198.51.100.20' -Z --parallel-max 50 'http://127.0.0.1:8080/api/ok?n=[1-600]' | sort | uniq -c)
n429=$(awk '$2 == 429 {print $1}' <<<"$codes"); n200=$(awk '$2 == 200 {print $1}' <<<"$codes")
reached=$(docker logs "$NET-gw" 2>&1 | grep -c 'REQ /api/ok')
[[ "${n429:-0}" -gt 0 && "${n200:-0}" -gt 0 && "$reached" == "${n200:-0}" ]]; check "one IP over the limit gets 429 ($n429 of 600); the gateway saw only the $reached allowed ones" $?
[[ "$(code -H 'CF-Connecting-IP: 198.51.100.21' http://127.0.0.1:8080/api/ok)" == 200 ]]; check "another IP is not limited" $?
codes=$(curl_in -o /dev/null -w '%{http_code}\n' -H 'CF-Connecting-IP: 198.51.100.22' -Z --parallel-max 50 'http://127.0.0.1:8080/api/v1/webhooks/vnpay?n=[1-300]' | sort -u)
[[ "$codes" == 200 ]]; check "GET /api/v1/webhooks/vnpay is never limited (300 requests)" $?

# --- slowloris: a header sent too slowly is cut at the 10 s header timeout ---
took=$(docker run --rm --network "container:$NET-envoy" "$PY_IMAGE" python -c "
import socket, time
s = socket.create_connection(('127.0.0.1', 8080)); t = time.time()
s.sendall(b'GET /api/x HTTP/1.1\r\nHost: x\r\nX-Slow: ')
s.settimeout(20)
try: s.recv(1024)
except Exception: pass
print(int(time.time() - t))")
[[ "$took" -ge 9 && "$took" -le 13 ]]; check "an unfinished request header is cut after ${took}s (limit 10 s)" $?

# --- a slow createOrder (22 s) is not cut: the route allows 30 s, not Envoy's default 15 s ---
[[ "$(code --max-time 40 http://127.0.0.1:8080/api/slow)" == 200 ]]; check "a 22 s request is answered, not cut" $?

# --- two gateways: one that stops being ready is taken out, nothing fails ---
gateway "$NET-gw2"
waitfor '[[ "$(stat cluster.gateway.membership_total)" == 2 && "$(stat cluster.gateway.membership_healthy)" == 2 ]]' 30
docker exec "$NET-gw" touch /tmp/unready
waitfor '[[ "$(stat cluster.gateway.membership_healthy)" == 1 ]]' 20
check "a gateway whose /readyz answers 503 is taken out" $?
bad=0
for _ in $(seq 1 40); do [[ "$(code http://127.0.0.1:8080/api/y)" == 200 ]] || bad=$((bad + 1)); done
[[ "$bad" == 0 ]]; check "40 requests while one gateway is out: $bad failed" $?
docker rm -f "$NET-gw" >/dev/null
docker rm -f "$NET-gw2" >/dev/null
gateway "$NET-gw" # recreated: a new address under the same name
waitfor '[[ "$(code http://127.0.0.1:8080/api/z)" == 200 ]]' 30
check "a gateway recreated under the same name is found again" $?

# --- overload: with the heap limit far below what Envoy uses, new requests are refused with 503, not killed by the OOM killer ---
sed 's/max_heap_size_bytes: [0-9]*/max_heap_size_bytes: 4194304/' "$INFRA/envoy/envoy.yaml" >"$TMP/overload.yaml"
chmod 644 "$TMP/overload.yaml"
envoy "$NET-envoy2" "$TMP/overload.yaml"
sleep 6
o=$(docker run --rm --network "container:$NET-envoy2" "$CURL_IMAGE" -s -i http://127.0.0.1:8080/api/x)
active=$(docker run --rm --network "container:$NET-envoy2" "$CURL_IMAGE" -s http://127.0.0.1:9901/stats | awk -F': ' '$1 == "overload.envoy.overload_actions.stop_accepting_requests.active" {print $2}')
[[ "$o" == *" 503"* && "$o" == *"envoy overloaded"* && "$active" == 1 ]]; check "with the heap over its limit a new request is refused as overloaded (503 'envoy overloaded', stop_accepting_requests active)" $?

echo
[[ "$fails" == 0 ]] && echo "edge test: all passed" || echo "edge test: $fails failed"
exit "$fails"

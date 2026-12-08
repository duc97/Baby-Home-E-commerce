#!/usr/bin/env bash
# Runs a k6 scenario from infra/loadtest against the running stack (through Envoy, every limit on) and prints what each container
# spent: CPU-seconds and peak memory from cgroup v2. k6's exit code is the verdict (its thresholds). Synthetic data only.
# Usage: scripts/loadtest.sh browse        (the stack and the catalog seed must be up; the obs profile is needed for the Grafana view)
set -uo pipefail
cd "$(dirname "$0")/.."
SCENARIO=${1:?usage: loadtest.sh <scenario> (a file in loadtest/)}
cg() { echo "/sys/fs/cgroup/system.slice/docker-$1.scope"; }
snap() { for id in $(docker compose ps -q); do d=$(cg "$id"); [ -r "$d/cpu.stat" ] && echo "$id $(awk '/^usage_usec/{u=$2} /^throttled_usec/{t=$2} END{print u, t+0}' "$d/cpu.stat")"; done; }
# As the superuser named in the compose file (the socket maps the OS user postgres to it, pg_ident.conf): there is no role called postgres.
PSQL=(docker compose exec -T -e PGOPTIONS='-c default_transaction_read_only=on' --user postgres postgres sh -c 'exec psql -U "$POSTGRES_USER" -X -At "$@"' psql)
# pg_stat_statements of the whole cluster (read from the order database): key|calls|total ms|query. Not reset, so the run is a delta.
pgss() { "${PSQL[@]}" -d order -c "SELECT dbid || '/' || queryid, calls, round(total_exec_time), left(regexp_replace(query, '\\s+', ' ', 'g'), 70) FROM pg_stat_statements" | sort -t'|' -k1,1; }

SILENCE=$(docker compose exec -T alertmanager amtool --alertmanager.url=http://localhost:9093 silence add 'alertname=~"SLOBurn.*|ServiceErrorsHigh"' -d 1h -c loadtest 2>/dev/null)
trap '[ -n "$SILENCE" ] && docker compose exec -T alertmanager amtool --alertmanager.url=http://localhost:9093 silence expire "$SILENCE" >/dev/null 2>&1' EXIT
echo "git $(git rev-parse --short HEAD), $(nproc) cores, k6 on cpuset ${LOADTEST_CPUSET:-0-1}"

BEFORE=$(snap)
[ -n "$BEFORE" ] || echo 'WARN: no cgroup v2 stats (systemd cgroup driver only): the table will be empty' >&2
ENVS=()
case $SCENARIO in
  signin) ENVS=(-e "USERS=${USERS:-100}") ;;
  flashsale|mix) # sessions from `signin` (USERS=5010: 5,000 buyers + 10 greedy; `mix` refreshes its own)
    [ -n "$(find ../.build/loadtest/sessions.ndjson -mmin -5 2>/dev/null)" ] || { echo "no sessions younger than 5 min (the first of them lasts ~15 min, and the run takes ~2): run  USERS=5010 scripts/loadtest.sh signin" >&2; exit 1; } ;;&
  flashsale) # then the sale itself (needs ORDER_SEED_DATABASE_URL and CATALOG_SEED_DATABASE_URL in your shell)
    SALE=$(cd ../backend && go run ./tools/promoseed -flash) || exit 1
    echo "$SALE"; while read -r kv; do case $kv in *=*) ENVS+=(-e "$kv") ;; esac; done <<<"$SALE"
    # RESTART_CACHE=1: restart the cache 30 s in (k6's setup takes ~10 s). order has no cache: this checks the gateway limiter and catalog cache fail open, not the quota
    [ "${RESTART_CACHE:-}" = 1 ] && { sleep 30; docker compose restart cache >/dev/null; } &
    RESTARTER=$! ;;
esac
if [ "$SCENARIO" = mix ]; then # after the checks above, so an early exit leaves no sampler behind
  PGBEFORE=$(pgss); [ -n "$PGBEFORE" ] || echo "WARN: no pg_stat_statements (is it created in the order database?): no statement table" >&2
  WAITS=$(mktemp) # a sample of what the active Postgres backends wait for, every 5 s
  while :; do "${PSQL[@]}" -c "SELECT coalesce(wait_event_type || ':' || wait_event, 'on CPU') FROM pg_stat_activity WHERE state = 'active' AND backend_type = 'client backend' AND pid <> pg_backend_pid()" >>"$WAITS" 2>/dev/null; sleep 5; done &
  SAMPLER=$!
  trap 'kill "$SAMPLER" 2>/dev/null; rm -f "$WAITS"; [ -n "$SILENCE" ] && docker compose exec -T alertmanager amtool --alertmanager.url=http://localhost:9093 silence expire "$SILENCE" >/dev/null 2>&1' EXIT
fi
mkdir -p ../.build/loadtest # sessions.ndjson, made by `signin`, holds dev tokens: gitignored
EXTRA=(); [ "$SCENARIO" = signin ] && { rm -f ../.build/loadtest/sessions.ndjson; EXTRA=(--console-output /sessions/sessions.ndjson); } # k6 appends
docker compose --profile loadtest run --rm --user "$(id -u)" ${ENVS[@]+"${ENVS[@]}"} k6 run ${EXTRA[@]+"${EXTRA[@]}"} --out experimental-prometheus-rw "/loadtest/$SCENARIO.js"
RC=$?
AFTER=$(snap)
[ -n "${RESTARTER:-}" ] && kill "$RESTARTER" 2>/dev/null # not still pending if k6 ended early
if [ "$SCENARIO" = flashsale ]; then
  sleep 10 # catalog ends the schedule from the order.flash_sale_ended event within seconds
  val() { sed -n "s/^$1=//p" <<<"$SALE"; }
  echo; echo "flash sale $(val SALE_ID) at git $(git rev-parse --short HEAD):"
  CHECKS=$("${PSQL[@]}" -v ON_ERROR_STOP=1 \
    -v sale="$(val SALE_ID)" -v sku1="$(val SKU1)" -v sku2="$(val SKU2)" -v stock1="$(val SKU1_STOCK)" -v stock2="$(val SKU2_STOCK)" < loadtest/flashsale-check.sql) || RC=1
  echo "$CHECKS"
  [ "$(grep -c '|t$' <<<"$CHECKS")" = 13 ] && ! grep -q '|f$' <<<"$CHECKS" || { echo "FAIL: not all 13 checks above are true (a missing line counts)"; RC=1; }
fi

echo; printf '%-34s %10s %10s %10s\n' container cpu_s throttled_s peak_MiB
join <(echo "$BEFORE" | sort) <(echo "$AFTER" | sort) | while read -r id b bt a at; do
  name=$(docker inspect -f '{{.Name}}' "$id" | tr -d /)
  LC_ALL=C printf '%-34s %10.1f %10.1f %10d\n' "$name" "$(echo "($a-$b)/1000000" | bc -l)" "$(echo "($at-$bt)/1000000" | bc -l)" "$(( $(cat "$(cg "$id")/memory.peak" 2>/dev/null || echo 0) / 1048576 ))"
done | sort -k2 -n -r
echo "note: throttled_s = time a container's CPU quota held it back (a saturated 1-CPU service); peak is since the container started; loopback latency is optimistic; k6 shares this host's cores (pinned to ${LOADTEST_CPUSET:-0-1}, its own CPU is not measured): take the final numbers with k6 on another machine"
if [ "$SCENARIO" = mix ]; then
  kill "$SAMPLER" 2>/dev/null
  echo; echo "Postgres, top 10 statements of the run by total time:"
  join -t'|' -a2 -e0 -o 0,1.2,1.3,2.2,2.3,2.4 <(echo "$PGBEFORE" | awk -F'|' '{print $1"|"$2"|"$3}') <(pgss | awk -F'|' '{print $1"|"$2"|"$3"|"$4}') \
    | awk -F'|' '{d=$5-$3; if (d > 0) printf "%8d ms %9d calls  %s\n", d, $4-$2, $6}' | sort -rn | head -10
  echo; echo "Postgres, what active backends waited for (samples):"; sort "$WAITS" | uniq -c | sort -rn | head -8
fi
exit $RC

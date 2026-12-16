#!/usr/bin/env bash
# Run by nhabe-host-metrics.timer every minute: writes what node-exporter's textfile collector serves as nhabe_* metrics --
# per-container state, the newest pgBackRest backup and pg_stat_archiver. It runs on the host (it needs `docker`) so no
# container ever gets the Docker socket. A probe that fails writes nhabe_probe_success{probe=..} 0 instead of aborting.
set -uo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_DIR="${NHABE_TEXTFILE_DIR:-/var/lib/nhabe/textfile}"
for t in docker jq; do command -v "$t" >/dev/null || { echo "host-metrics: $t is not installed" >&2; exit 1; }; done
tmp="$(mktemp "$OUT_DIR/.nhabe.XXXXXX")" || { echo "host-metrics: cannot write to $OUT_DIR (create it, owned by the user running this)" >&2; exit 1; }
trap 'rm -f "$tmp"' EXIT
compose() { (cd "$INFRA" && docker compose "$@"); }
probe() { echo "nhabe_probe_success{probe=\"$1\"} $2"; }

{
  if project=$(compose config --format json | jq -er .name) &&
    ids=$(docker ps -aq --filter "label=com.docker.compose.project=$project") &&
    { [ -z "$ids" ] || state=$(docker inspect --format \
      '{{.Name}} {{.State.Running}} {{.RestartCount}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}} {{.HostConfig.RestartPolicy.Name}}' $ids); }; then
    # Containers that should always run (restart policy "no" = one-shot tools, ignored).
    while read -r name running restarts health policy; do
      [ -z "$name" ] || [ "$policy" = no ] && continue
      l="name=\"${name#/}\""
      echo "nhabe_container_running{$l} $([ "$running" = true ] && echo 1 || echo 0)"
      echo "nhabe_container_restart_count{$l} $restarts"
      [ "$health" = none ] || echo "nhabe_container_unhealthy{$l} $([ "$health" = unhealthy ] && echo 1 || echo 0)"
    done <<<"${state:-}"
    probe docker 1
  else
    probe docker 0
  fi

  echo 'nhabe_pgbackrest_repo_configured{repo="1"} 1'
  compose exec -T postgres test -s /etc/pgbackrest/conf.d/repo2.conf && echo 'nhabe_pgbackrest_repo_configured{repo="2"} 1'
  # One series per repository that has a backup: repo1 local, repo2 the encrypted off-machine copy.
  if ts=$(compose exec -T --user postgres postgres pgbackrest --stanza=main info --output=json |
    jq -er '.[0].backup | group_by(.database["repo-key"])[] | "nhabe_pgbackrest_last_backup_timestamp_seconds{repo=\"\(.[0].database["repo-key"])\"} \(map(.timestamp.stop) | max)"'); then
    echo "$ts"
    probe pgbackrest 1
  else
    probe pgbackrest 0
  fi

  if row=$(compose exec -T --user postgres postgres sh -c 'psql -U "$POSTGRES_USER" -Atc "select coalesce(extract(epoch from last_failed_time),0), coalesce(extract(epoch from last_archived_time),0) from pg_stat_archiver"') &&
    [ -n "$row" ]; then
    echo "nhabe_pg_archiver_last_failed_timestamp_seconds ${row%|*}"
    echo "nhabe_pg_archiver_last_archived_timestamp_seconds ${row#*|}"
    probe pg_archiver 1
  else
    probe pg_archiver 0
  fi

  # Events that need a person: a consumer's parked failed_events, an outbox row the relay cannot send, DEAD notifications.
  # One exec for every database (same superuser and socket as pg_archiver above). Each table is checked with to_regclass first:
  # content has neither table, notification has no outbox, and cart has an outbox but no relay (a row there would alert for ever),
  # so the outbox is read only where a service runs outbox.Relay -- keep that list in step with the services' cmd/server.
  if ev=$(compose exec -T --user postgres postgres sh -s <<'INNER'
q() { psql -U "$POSTGRES_USER" -d "$1" -v ON_ERROR_STOP=1 -At -F ' ' -c "$2"; }
has() { r=$(q "$1" "select to_regclass('$2') is not null") || exit 1; [ "$r" = t ]; }
for db in catalog user cart order payment notification; do
  if has "$db" failed_events; then echo "failed $db $(q "$db" "select count(*) from failed_events where resolved_at is null")" || exit 1; fi
done
for db in catalog user order payment config; do
  if has "$db" outbox; then echo "outbox $db $(q "$db" "select count(*), coalesce(extract(epoch from now() - min(created_at)), 0)::bigint from outbox where sent_at is null")" || exit 1; fi
done
if has notification notifications; then echo "dead notification $(q notification "select count(*) from notifications where status = 'DEAD'")" || exit 1; fi
exit 0
INNER
  ); then
    while read -r kind db a b; do
      case "$kind" in
        failed) echo "nhabe_failed_events_open{db=\"$db\"} $a" ;;
        outbox) echo "nhabe_outbox_unsent{db=\"$db\"} $a"; echo "nhabe_outbox_oldest_unsent_age_seconds{db=\"$db\"} $b" ;;
        dead) echo "nhabe_notifications_dead{db=\"$db\"} $a" ;;
      esac
    done <<<"$ev"
    probe pg_events 1
  else
    probe pg_events 0
  fi
} >"$tmp"

chmod 0644 "$tmp" && mv "$tmp" "$OUT_DIR/nhabe.prom"

#!/usr/bin/env bash
# ZFS snapshots of the Postgres data dataset — the RDS "manual snapshot" equivalent:
#   snapshot.sh save <name>         instant, online (crash-consistent, like an EBS snapshot)
#   snapshot.sh list
#   snapshot.sh delete <name>
#   snapshot.sh restore-new <name>  start a copy on 127.0.0.1:5433; main cluster untouched
#   snapshot.sh rollback <name>     main cluster back to the snapshot's time, via pgBackRest PITR
# Requires the data mount to be a ZFS dataset (docker-compose.zfs.yml, see infra/README.md).
#
# Why rollback goes through PITR instead of `zfs rollback`: rewinding the data files alone
# makes Postgres re-write WAL segments pgBackRest has already archived (same names, different
# content) and archiving jams; `zfs rollback` also destroys every newer snapshot.
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RESTORE_VOLUME="nhabe-postgres-restore-data"
# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose --profile restore "$@"); }
usage() { echo "usage: $0 save <name> | list | delete <name> | restore-new <name> | rollback <name>" >&2; exit 2; }

mountpoint() {
  local id
  id="$(compose ps -q postgres)"
  [[ -n "$id" ]] || { echo "postgres is not running" >&2; exit 1; }
  docker inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/cluster"}}{{.Source}}{{end}}{{end}}' "$id"
}

dataset() {
  local mp ds
  mp="$(mountpoint)"
  if ! ds="$(zfs list -H -o name "$mp" 2>/dev/null)" || [[ "$(zfs get -H -o value mountpoint "$ds")" != "$mp" ]]; then
    echo "postgres data (${mp}) is not the root of a ZFS dataset — see infra/README.md" >&2
    exit 1
  fi
  echo "$ds"
}

cmd="${1:-}"
name="${2:-}"
[[ "$cmd" == "list" || "$name" =~ ^[A-Za-z0-9._-]+$ ]] || usage
ds="$(dataset)"

case "$cmd" in
  save)
    zfs snapshot "${ds}@${name}"
    echo "saved ${ds}@${name}"
    ;;
  list)
    zfs list -t snapshot -o name,creation,used -s creation "$ds"
    ;;
  delete)
    zfs destroy "${ds}@${name}"
    echo "deleted ${ds}@${name}"
    ;;
  restore-new)
    snap="$(mountpoint)/.zfs/snapshot/${name}"
    zfs list -H -o name "${ds}@${name}" >/dev/null
    compose rm -sf postgres-restore >/dev/null 2>&1
    docker volume rm -f "$RESTORE_VOLUME" >/dev/null
    # Copy (not clone): a non-root user cannot mount a ZFS clone on Linux.
    compose run --rm --no-deps --user root --entrypoint sh -v "${snap}:/snapshot:ro" postgres-restore -c \
      'cp -a /snapshot/pgdata "$PGDATA" && rm -f "$PGDATA/postmaster.pid"'
    compose up -d --wait postgres-restore
    echo "snapshot '${name}' is running: docker compose --profile restore exec --user postgres postgres-restore psql -U ${POSTGRES_USER:-nhabe} # the network refuses the superuser (pg_hba.conf)"
    echo "when done: ${INFRA}/scripts/restore.sh discard"
    ;;
  rollback)
    created="$(zfs get -Hp -o value creation "${ds}@${name}")"
    target="$(date -u -d "@${created}" '+%Y-%m-%d %H:%M:%S+00')"
    echo "snapshot '${name}' was taken at ${target} — rolling back via PITR (±1s precision)"
    exec "${INFRA}/scripts/restore.sh" in-place "$target"
    ;;
  *)
    usage
    ;;
esac

#!/usr/bin/env bash
# Point-in-time restore from pgBackRest, RDS-style:
#   restore.sh new <target>       restore into a separate instance on 127.0.0.1:5433; main cluster untouched
#   restore.sh in-place <target>  overwrite the main cluster (asks for confirmation)
#   restore.sh discard            remove the separate instance and its data
# <target> is `latest` or a UTC time such as "2026-09-28 10:54:36+00".
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RESTORE_VOLUME="nhabe-postgres-restore-data"
# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose --profile restore "$@"); }
usage() { echo "usage: $0 new <target> | in-place <target> | discard   (target: latest | \"YYYY-MM-DD HH:MM:SS+00\")" >&2; exit 2; }

target_args() {
  if [[ "$1" == "latest" ]]; then
    return
  fi
  printf '%s\n' --type=time "--target=$1" --target-action=promote
}

wait_ready() {
  until compose exec -T "$1" pg_isready -q; do sleep 1; done
}

discard() {
  compose rm -sf postgres-restore >/dev/null 2>&1
  docker volume rm -f "$RESTORE_VOLUME" >/dev/null
}

cmd="${1:-}"
case "$cmd" in
  new)
    [[ $# -eq 2 ]] || usage
    mapfile -t args < <(target_args "$2")
    discard
    compose run --rm --no-deps --user postgres --entrypoint sh postgres-restore -c \
      'mkdir -m 700 "$PGDATA" && exec pgbackrest --stanza=main "$@" restore' sh "${args[@]}"
    compose up -d --wait postgres-restore
    echo "restored copy at '$2' is running: psql -h 127.0.0.1 -p 5433 -U ${POSTGRES_USER:-nhabe}"
    echo "when done: $0 discard"
    ;;
  in-place)
    [[ $# -eq 2 ]] || usage
    mapfile -t args < <(target_args "$2")
    read -r -p "Restore the ENTIRE main Postgres cluster to '$2'? Current data is overwritten. Type 'restore' to continue: " answer
    [[ "$answer" == "restore" ]] || { echo "aborted"; exit 1; }
    compose stop postgres
    compose run --rm --no-deps --user postgres --entrypoint pgbackrest postgres \
      --stanza=main --delta "${args[@]}" restore
    compose start postgres
    wait_ready postgres
    echo "main cluster restored to '$2'"
    ;;
  discard)
    discard
    echo "restored copy removed"
    ;;
  *)
    usage
    ;;
esac

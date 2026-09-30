#!/usr/bin/env bash
# pgBackRest (local repo volume): infra/scripts/backup.sh [full|diff|incr|info]
#   full/diff/incr take a backup (incr is promoted to full when no full exists yet);
#   info lists backups and the WAL archive range, i.e. which points in time are restorable.
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose "$@"); }
pgbackrest() { compose exec -T --user postgres postgres pgbackrest --stanza=main "$@"; }

mode="${1:-incr}"
case "$mode" in
  full | diff | incr)
    pgbackrest stanza-create
    pgbackrest check
    pgbackrest --type="$mode" backup
    pgbackrest info
    ;;
  info)
    pgbackrest info
    ;;
  *)
    echo "usage: $0 [full|diff|incr|info]" >&2
    exit 2
    ;;
esac

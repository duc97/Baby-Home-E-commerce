#!/usr/bin/env bash
# pgBackRest: infra/scripts/backup.sh [full|diff|incr|verify|info]
#   full/diff/incr take a backup of every repository that is configured, one at a time (incr is promoted to full when a repository
#   has no full yet): repo1 is the local volume, repo2 the encrypted off-machine copy, which exists once vault-agent-postgres has
#   rendered its settings. A repository that fails does not stop the other; the exit code says so.
#   verify checks every repository's files against their checksums (monthly, nhabe-backup-verify.timer).
#   info lists backups and the WAL archive range, i.e. which points in time are restorable.
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Run from infra/ (no -f) so COMPOSE_FILE in the local env file can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose "$@"); }
pgbackrest() { compose exec -T --user postgres postgres pgbackrest --stanza=main "$@"; }

repos=(1)
compose exec -T postgres test -s /etc/pgbackrest/conf.d/repo2.conf && repos+=(2)

mode="${1:-incr}"
failed=0
case "$mode" in
  full | diff | incr)
    # idempotent, and they cover every configured repository (neither takes --repo)
    { pgbackrest stanza-create && pgbackrest check; } || failed=1
    for r in "${repos[@]}"; do
      pgbackrest --repo="$r" --type="$mode" backup ||
        { echo "backup to repo$r failed" >&2; failed=1; }
    done
    pgbackrest info
    ;;
  verify)
    for r in "${repos[@]}"; do pgbackrest --repo="$r" verify || { echo "verify of repo$r failed" >&2; failed=1; }; done
    ;;
  info)
    pgbackrest info
    ;;
  *)
    echo "usage: $0 [full|diff|incr|verify|info]" >&2
    exit 2
    ;;
esac
exit "$failed"

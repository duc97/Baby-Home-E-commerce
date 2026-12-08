#!/usr/bin/env bash
# Point-in-time restore from pgBackRest, RDS-style:
#   restore.sh new <target>       restore into a separate instance on 127.0.0.1:5433; main cluster untouched
#   restore.sh in-place <target>  overwrite the main cluster (asks for confirmation)
#   restore.sh discard            remove the separate instance and its data
# <target> is `latest` or a UTC time such as "2026-09-28 10:54:36+00".
# NHABE_RESTORE_REPO=2 restores from the encrypted off-machine repository (`new`: the restored copy mounts repo2 alone, as the drill
# after losing the machine must); put the passphrase from your OFFLINE copy in PGBACKREST_REPO2_CIPHER_PASS first.
set -euo pipefail

INFRA="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RESTORE_VOLUME="nhabe-postgres-restore-data"
# Run from infra/ (no -f) so COMPOSE_FILE in infra/.env can add docker-compose.zfs.yml.
compose() { (cd "$INFRA" && docker compose --profile restore "$@"); }
# The base compose file mounts repo2 only (the drill): without repo1 there is nothing to default to.
if [[ -z "${NHABE_RESTORE_REPO:-}" ]] && ! compose config --format json | jq -e '.services["postgres-restore"].volumes[] | select(.target == "/var/lib/pgbackrest")' >/dev/null; then
  NHABE_RESTORE_REPO=2
fi
usage() { echo "usage: $0 new <target> | in-place <target> | discard   (target: latest | \"YYYY-MM-DD HH:MM:SS+00\")" >&2; exit 2; }

target_args() {
  [[ -z "${NHABE_RESTORE_REPO:-}" ]] || printf '%s\n' "--repo=$NHABE_RESTORE_REPO"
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
    echo "restored copy at '$2' is running: docker compose --profile restore exec --user postgres postgres-restore psql -U ${POSTGRES_USER:-nhabe} # the network refuses the superuser (pg_hba.conf)"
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
    # The restore also rewound the Vault-issued v-... users and vault_admin's password, but not Vault's leases: the agents would keep
    # rendering credentials that no longer exist. Vault needs your root token, so this script does not run it.
    echo "NEXT (README, 'After an in-place restore'): revoke Vault's database leases and restart the vault-agent-* containers"
    ;;
  discard)
    discard
    echo "restored copy removed"
    ;;
  *)
    usage
    ;;
esac

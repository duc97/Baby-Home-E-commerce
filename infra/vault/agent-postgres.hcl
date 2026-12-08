# Vault Agent for Postgres: renders the pgBackRest off-machine repository settings (repo2: its cipher passphrase) to a file.
# Postgres only reads the file and must NOT depend on this agent: Vault is sealed after a reboot and the database has to come up anyway;
# without the file pgBackRest simply has no repo2 and archives to repo1 alone.
pid_file = "/tmp/vault-agent.pid"

vault {
  address = "http://vault:8200"
}

auto_auth {
  method "approle" {
    config = {
      role_id_file_path   = "/vault/auth/role_id"
      secret_id_file_path = "/vault/auth/secret_id"
      # Dev: keep the file so the agent can log in again after a restart.
      # Production: deliver a response-wrapped secret_id and let the agent delete it.
      remove_secret_id_file_after_reading = false
    }
  }
}

template_config {
  # Keep retrying while Vault is sealed or unreachable instead of exiting.
  exit_on_retry_failure = false
}

template {
  source      = "/vault/templates/pgbackrest-repo2.ctmpl"
  destination = "/vault/file/repo2.conf"
  # 0444: the server process runs archive_command as postgres after gosu dropped every supplementary group, so no group_add can
  # grant read access. The volume is mounted only into this agent and the postgres container, which needs the passphrase anyway.
  perms       = "0444"
}

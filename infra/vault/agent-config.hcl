# Vault Agent for config: logs in with AppRole, keeps a dynamic Postgres credential rendered to a
# file, and re-renders it before the lease expires. config only reads the files
# (CONFIG_DATABASE_URL_FILE, ...) and never talks to Vault itself.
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
  source      = "/vault/templates/config-database-url.ctmpl"
  destination = "/vault/file/database_url"
  perms       = "0644"
}

# The callers' public keys (B4.2), read once at startup (CONFIG_TRUSTED_CALLERS_FILE): not secret.
template {
  source      = "/vault/templates/config-trusted-callers.ctmpl"
  destination = "/vault/file/trusted_callers"
  perms       = "0644"
}

# The migrator credential (DDL rights) for the <svc>-migrate job, in a volume only that job mounts: the service never sees it.
template {
  source      = "/vault/templates/config-migrate-url.ctmpl"
  destination = "/vault/logs/database_url" # /vault/logs: the one other directory the image makes writable for the agent; the agent logs to stdout
  perms       = "0644"
}

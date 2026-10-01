# Vault Agent for catalog: logs in with AppRole, keeps a dynamic Postgres credential
# rendered to a file, and re-renders it before the lease expires. catalog only reads the
# file (CATALOG_DATABASE_URL_FILE) and never talks to Vault itself.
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
  source      = "/vault/templates/catalog-database-url.ctmpl"
  destination = "/vault/file/database_url"
  perms       = "0644"
}

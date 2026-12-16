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
  # Re-read the KV entries every minute, so a config_token stored by the operator reaches the service quickly.
  static_secret_render_interval = "1m"
}

template {
  source      = "/vault/templates/catalog-database-url.ctmpl"
  destination = "/vault/file/database_url"
  perms       = "0644"
}

# Read once at startup (CATALOG_CACHE_URL_FILE): restart catalog after changing it.
template {
  source      = "/vault/templates/catalog-cache-url.ctmpl"
  destination = "/vault/file/cache_url"
  perms       = "0644"
}

# The callers' public keys (B4.2), read once at startup (CATALOG_TRUSTED_CALLERS_FILE): not secret.
template {
  source      = "/vault/templates/catalog-trusted-callers.ctmpl"
  destination = "/vault/file/trusted_callers"
  perms       = "0644"
}

# A private seed (B7.5) that signs catalog's service tokens to order. 0440, owned by the agent's user (vault, gid 1000):
# the catalog container joins group 1000 (compose group_add) to read it.
template {
  source      = "/vault/templates/catalog-service-key.ctmpl"
  destination = "/vault/file/service_key"
  perms       = "0440"
}

# The migrator credential (DDL rights) for the <svc>-migrate job, in a volume only that job mounts: the service never sees it.
template {
  source      = "/vault/templates/catalog-migrate-url.ctmpl"
  destination = "/vault/logs/database_url" # /vault/logs: the one other directory the image makes writable for the agent; the agent logs to stdout
  perms       = "0644"
}

# The device token for the service's own tunables (B13.1), 0440 + group 1000 like the keys above. Empty until the operator
# stores config_token in the service's KV entry (infra/README.md "Service tunables"): an empty file means the tunables are off.
template {
  source      = "/vault/templates/catalog-config-token.ctmpl"
  destination = "/vault/file/config_token"
  perms       = "0440"
}

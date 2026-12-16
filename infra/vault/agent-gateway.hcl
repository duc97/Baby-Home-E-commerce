# Vault Agent for gateway: logs in with AppRole and keeps the gateway's static secrets
# rendered to files (KV v2, re-read every 5 minutes). gateway reads them once at startup
# (GATEWAY_CACHE_URL_FILE, GATEWAY_EDGE_SECRET_FILE, GATEWAY_UNLEASH_TOKEN_FILE, GATEWAY_SERVICE_KEY_FILE, GATEWAY_CSRF_KEYS_FILE): restart it after changing one.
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
  source      = "/vault/templates/gateway-cache-url.ctmpl"
  destination = "/vault/file/cache_url"
  perms       = "0644"
}

template {
  source      = "/vault/templates/edge-secret.ctmpl"
  destination = "/vault/file/edge_secret"
  perms       = "0644"
}

template {
  source      = "/vault/templates/unleash-token.ctmpl"
  destination = "/vault/file/unleash_token"
  perms       = "0644"
}

# A private seed (B4.2). 0440, owned by the agent's user (vault, gid 1000): the gateway container
# joins group 1000 (compose group_add) to read it, where 0400 would lock the nonroot service out.
# The volume is mounted nowhere else.
template {
  source      = "/vault/templates/gateway-service-key.ctmpl"
  destination = "/vault/file/service_key"
  perms       = "0440"
}

# The key of the CSRF tokens (B4.4): private like the seed above, so the same 0440 + group 1000.
template {
  source      = "/vault/templates/gateway-csrf-key.ctmpl"
  destination = "/vault/file/csrf_key"
  perms       = "0440"
}

# The device token for the service's own tunables (B13.1), 0440 + group 1000 like the keys above. Empty until the operator
# stores config_token in the service's KV entry (infra/README.md "Service tunables"): an empty file means the tunables are off.
template {
  source      = "/vault/templates/gateway-config-token.ctmpl"
  destination = "/vault/file/config_token"
  perms       = "0440"
}

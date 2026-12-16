# Vault Agent for tracking: logs in with AppRole and keeps the key behind its user codes rendered to a file. tracking has no database,
# so there is no credential to renew; it reads the file (TRACKING_PSEUDONYM_KEY_FILE) and never talks to Vault itself.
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

# 0440, owned by the agent's user (vault, gid 1000): the tracking container joins group 1000 (compose group_add) to read it.
template {
  source      = "/vault/templates/tracking-pseudonym-key.ctmpl"
  destination = "/vault/file/pseudonym_key"
  perms       = "0440"
}

# The device token for the service's own tunables (B13.1), 0440 + group 1000 like the keys above. Empty until the operator
# stores config_token in the service's KV entry (infra/README.md "Service tunables"): an empty file means the tunables are off.
template {
  source      = "/vault/templates/tracking-config-token.ctmpl"
  destination = "/vault/file/config_token"
  perms       = "0440"
}

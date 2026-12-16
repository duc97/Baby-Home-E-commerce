# Vault Agent for user: logs in with AppRole, keeps a dynamic Postgres credential rendered to a
# file (re-rendered before the lease expires: user's pool re-reads it per connection), and renders
# the static secrets from KV. user reads the static ones once at startup (USER_CACHE_URL_FILE,
# USER_OTP_KEY_FILE, USER_TURNSTILE_SECRET_FILE, USER_JWT_KEYS_FILE, USER_ADMIN_JWT_KEYS_FILE, USER_TRUSTED_CALLERS_FILE): restart it after changing one.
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
  source      = "/vault/templates/user-database-url.ctmpl"
  destination = "/vault/file/database_url"
  perms       = "0644"
}

template {
  source      = "/vault/templates/user-cache-url.ctmpl"
  destination = "/vault/file/cache_url"
  perms       = "0644"
}

template {
  source      = "/vault/templates/user-otp-key.ctmpl"
  destination = "/vault/file/otp_key"
  perms       = "0644"
}

template {
  source      = "/vault/templates/user-turnstile-secret.ctmpl"
  destination = "/vault/file/turnstile_secret"
  perms       = "0644"
}

# The access-token signing seeds (B4.2): private, so 0440 and group 1000 (see agent-gateway.hcl).
template {
  source      = "/vault/templates/user-jwt-keys.ctmpl"
  destination = "/vault/file/jwt_keys"
  perms       = "0440"
}

# The staff access-token signing seeds (B4.6b2): their own set, 0440 and group 1000 like jwt_keys.
template {
  source      = "/vault/templates/user-admin-jwt-keys.ctmpl"
  destination = "/vault/file/admin_jwt_keys"
  perms       = "0440"
}

# The callers' public keys: not secret.
template {
  source      = "/vault/templates/user-trusted-callers.ctmpl"
  destination = "/vault/file/trusted_callers"
  perms       = "0644"
}

# The migrator credential (DDL rights) for the <svc>-migrate job, in a volume only that job mounts: the service never sees it.
template {
  source      = "/vault/templates/user-migrate-url.ctmpl"
  destination = "/vault/logs/database_url" # /vault/logs: the one other directory the image makes writable for the agent; the agent logs to stdout
  perms       = "0644"
}

# The device token for the service's own tunables (B13.1), 0440 + group 1000 like the keys above. Empty until the operator
# stores config_token in the service's KV entry (infra/README.md "Service tunables"): an empty file means the tunables are off.
template {
  source      = "/vault/templates/user-config-token.ctmpl"
  destination = "/vault/file/config_token"
  perms       = "0440"
}

# Vault Agent for the cache: renders its password as a redis.conf line; the cache reads it once at start: restart it (and the clients, whose URLs
# carry the password) after a rotation.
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
  exit_on_retry_failure = false
}

template {
  source      = "/vault/templates/cache-conf.ctmpl"
  destination = "/vault/file/redis.conf"
  perms       = "0644"
}

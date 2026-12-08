# Vault Agent for Envoy: renders X-Edge-Secret (B3.6) to a file; Envoy reads it once at start (compose exports it): restart Envoy after a rotation.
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
  source      = "/vault/templates/edge-secret.ctmpl"
  destination = "/vault/file/edge_secret"
  perms       = "0644"
}

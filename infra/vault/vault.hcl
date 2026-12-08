ui = true

# Recommended with integrated (raft) storage: raft memory-maps its data file,
# and mlock of mapped files can exhaust memory.
disable_mlock = true

storage "raft" {
  path    = "/vault/file"
  node_id = "vault-dev-1"
}

listener "tcp" {
  address = "0.0.0.0:8200"
  # Dev only: traffic stays on 127.0.0.1 and the nhabe-dev network. Production needs TLS (B9).
  tls_disable = true
}

api_addr     = "http://vault:8200"
cluster_addr = "http://vault:8201"

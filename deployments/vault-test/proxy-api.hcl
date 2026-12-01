# API Vault Proxy (P001 S5): AppRole metapus-api with api-policy.hcl.template.
# The processing worker uses proxy-test.hcl / its own proxy with metapus-worker.
vault {
  address = "https://vault-test:8200"
  ca_cert = "/vault-proxy/ca/ca.crt"

  retry {
    num_retries = 5
  }
}

auto_auth {
  method {
    type       = "approle"
    mount_path = "auth/approle"

    config = {
      role_id_file_path                   = "/run/metapus/vault-role/role-id"
      secret_id_file_path                 = "/run/metapus/vault-bootstrap/wrapped-secret-id"
      remove_secret_id_file_after_reading = true
      secret_id_response_wrapping_path    = "auth/approle/role/metapus-api/secret-id"
    }
  }
}

api_proxy {
  use_auto_auth_token = "force"
}

listener "tcp" {
  address     = "0.0.0.0:8100"
  tls_disable = true
}

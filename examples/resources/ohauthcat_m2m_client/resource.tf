resource "ohauthcat_m2m_client" "worker" {
  name                 = "billing-worker"
  audiences            = ["https://api.example.com"]
  scopes               = ["invoices:read"]
  access_token_seconds = 900
}

output "worker_client_secret" {
  value     = ohauthcat_m2m_client.worker.client_secret
  sensitive = true
}

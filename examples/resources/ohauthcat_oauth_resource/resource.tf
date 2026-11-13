resource "ohauthcat_oauth_resource" "api" {
  identifier = "https://api.example.com"
  name       = "Example API"
  kind       = "api"
  scopes     = [ohauthcat_oauth_scope.invoices_read.name]
}

resource "ohauthcat_oauth_scope" "invoices_read" {
  name        = "invoices:read"
  description = "Read your invoices"
}

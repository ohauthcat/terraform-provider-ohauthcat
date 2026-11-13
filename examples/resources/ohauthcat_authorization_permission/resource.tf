resource "ohauthcat_authorization_permission" "invoices_read" {
  slug        = "invoices:read"
  name        = "Read invoices"
  description = "View invoices and receipts."
}

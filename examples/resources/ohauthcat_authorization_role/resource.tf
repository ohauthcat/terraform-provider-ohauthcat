resource "ohauthcat_authorization_role" "billing" {
  slug        = "billing"
  name        = "Billing"
  priority    = 10
  permissions = [ohauthcat_authorization_permission.invoices_read.slug]
}

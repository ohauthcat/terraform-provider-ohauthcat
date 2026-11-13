resource "ohauthcat_audit_log_schema" "invoice_paid" {
  action  = "invoice.paid"
  targets = jsonencode([{ type = "invoice" }])
}

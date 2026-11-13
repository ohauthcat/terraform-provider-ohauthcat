resource "ohauthcat_organization_allowed_intents" "acme" {
  organization_id = ohauthcat_organization.acme.id
  allowed_intents = ["sso", "dsync", "audit_logs"]
}

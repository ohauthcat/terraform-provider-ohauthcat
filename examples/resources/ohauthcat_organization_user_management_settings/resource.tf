resource "ohauthcat_organization_user_management_settings" "acme" {
  organization_id = ohauthcat_organization.acme.id
  sso_required    = true
  mfa_required    = false
  methods         = ["sso", "passkey"]
}

# Force SSO for everyone with an acme.com address.
resource "ohauthcat_sign_in_policy" "force_sso" {
  organization_id = ohauthcat_organization.acme.id
  kind            = "force_sso"
  config          = jsonencode({ domains = ["acme.com"] })
}

# Sessions last at most 8 hours.
resource "ohauthcat_sign_in_policy" "session" {
  organization_id = ohauthcat_organization.acme.id
  kind            = "session"
  config          = jsonencode({ max_age_seconds = 28800 })
}

resource "ohauthcat_portal_profile" "default" {
  name                = "Okta and Entra only"
  allowed_idps        = ["okta", "entra"]
  allowed_features    = ["sso", "dsync"]
  required_attributes = ["email", "first_name", "last_name"]
}

resource "ohauthcat_directory" "okta" {
  organization_id = ohauthcat_organization.acme.id
  idp             = "okta"
  name            = "Okta SCIM"
}

output "scim_base_url" {
  value = ohauthcat_directory.okta.scim_base_url
}

output "scim_token" {
  value     = ohauthcat_directory.okta.scim_token
  sensitive = true
}

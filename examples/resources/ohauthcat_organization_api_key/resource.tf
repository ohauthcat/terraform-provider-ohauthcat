resource "ohauthcat_organization_api_key" "ci" {
  organization_id = ohauthcat_organization.acme.id
  name            = "ci"
  scopes          = ["users:read"]
}

# Roll the key with: terraform apply -replace=ohauthcat_organization_api_key.ci
output "ci_api_key" {
  value     = ohauthcat_organization_api_key.ci.secret
  sensitive = true
}

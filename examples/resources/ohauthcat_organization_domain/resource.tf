resource "ohauthcat_organization_domain" "acme" {
  organization_id    = ohauthcat_organization.acme.id
  domain             = "acme.com"
  include_subdomains = true
}

# Publish this TXT record in the domain's DNS to verify it.
output "acme_verification_record" {
  value = ohauthcat_organization_domain.acme.verification_record
}

resource "ohauthcat_custom_domain" "portal" {
  type     = "portal"
  hostname = "sso.example.com"
}

# Publish these records, then verify the domain in the dashboard.
output "portal_dns_records" {
  value = ohauthcat_custom_domain.portal.dns_records
}

# The target organization must have verified each routing domain.
resource "ohauthcat_connection_share" "subsidiary" {
  connection_id   = ohauthcat_connection.okta.id
  organization_id = ohauthcat_organization.subsidiary.id
  routing_domains = ["subsidiary.example.com"]
  owner_consent   = true
}

resource "ohauthcat_organization_profile" "acme" {
  organization_id = ohauthcat_organization.acme.id
  slug            = "acme"
  primary_color   = "#1a73e8"
}

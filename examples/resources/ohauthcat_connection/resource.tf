# SAML from an IdP metadata URL. routing_domains must be domains of the
# organization (ohauthcat_organization_domain).
resource "ohauthcat_connection" "okta" {
  organization_id   = ohauthcat_organization.acme.id
  type              = "saml"
  name              = "Okta"
  catalogue_idp     = "okta"
  saml_metadata_url = "https://acme.okta.com/app/exk1/sso/saml/metadata"
  routing_domains   = ["acme.com"]
}

# SAML with the IdP values entered by hand.
resource "ohauthcat_connection" "adfs" {
  organization_id = ohauthcat_organization.acme.id
  type            = "saml"
  saml_manual = {
    idp_entity_id   = "http://adfs.acme.com/adfs/services/trust"
    sso_url         = "https://adfs.acme.com/adfs/ls/"
    certificate_pem = file("${path.module}/adfs-signing.pem")
  }
}

# OIDC.
variable "entra_client_secret" {
  type      = string
  sensitive = true
}

resource "ohauthcat_connection" "entra" {
  organization_id    = ohauthcat_organization.acme.id
  type               = "oidc"
  oidc_discovery_url = "https://login.microsoftonline.com/<tenant>/v2.0/.well-known/openid-configuration"
  oidc_client_id     = "00000000-0000-0000-0000-000000000000"
  oidc_client_secret = var.entra_client_secret
}

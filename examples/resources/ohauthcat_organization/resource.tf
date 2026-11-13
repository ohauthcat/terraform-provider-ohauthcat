resource "ohauthcat_organization" "acme" {
  name            = "Acme Inc."
  external_id     = "acme"
  allowed_intents = ["sso", "dsync", "domain_verification"]
  consent_screen  = "environment_default"

  metadata = {
    plan = "enterprise"
  }
}

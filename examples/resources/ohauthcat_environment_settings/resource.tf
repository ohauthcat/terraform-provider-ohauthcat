resource "ohauthcat_environment_settings" "this" {
  consent_screen_default = "on"
  support_email          = "it-help@example.com"
  disabled_notices       = ["cert_expiry"]
  portal_success_urls = {
    sso = "https://app.example.com/settings/sso"
  }
}

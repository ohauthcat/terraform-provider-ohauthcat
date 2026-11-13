resource "ohauthcat_user_management_settings" "this" {
  methods                  = ["password", "passkey", "social"]
  password_min_length      = 12
  password_history         = 5
  password_check_breached  = true
  bind_browser             = true
  mfa_policy               = "optional"
  linking_rule             = "verified_email"
  session_absolute_seconds = 604800
  session_idle_seconds     = 86400
  app_name                 = "Acme"
  require_name             = true
  native_app_origins = [
    "ios:ABCDE12345.com.acme.app",
    "android:apk-key-hash:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
  ]
  android_apps = [{
    package_name = "com.acme.app"
    apk_key_hash = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
  }]
}

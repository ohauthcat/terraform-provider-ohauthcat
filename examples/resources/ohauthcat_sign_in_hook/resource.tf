resource "ohauthcat_sign_in_hook" "enrich" {
  point      = "pre_profile_issue"
  url        = "https://hooks.example.com/ohauthcat/sign-in"
  fail_mode  = "open"
  timeout_ms = 1500
}

resource "ohauthcat_ssf_stream" "receiver" {
  delivery_method      = "push"
  endpoint_url         = "https://security.example.com/ssf/events"
  authorization_header = "Bearer ${var.ssf_receiver_token}"
  events_requested = [
    "https://schemas.openid.net/secevent/caep/event-type/session-revoked",
  ]
}

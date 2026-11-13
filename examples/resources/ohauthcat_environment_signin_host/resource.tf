# Make login.example.com the active sign-in host. New end-user passkeys bind
# to it; existing passkeys keep working only on the host they were created on.
resource "ohauthcat_environment_signin_host" "this" {
  hostname                  = "login.example.com"
  rp_id_scope               = "hostname"
  acknowledge_passkey_reset = true
}

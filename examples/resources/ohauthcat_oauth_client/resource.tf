resource "ohauthcat_oauth_client" "app" {
  name                      = "Example app"
  type                      = "confidential"
  grant_types               = ["authorization_code", "refresh_token"]
  redirect_uris             = ["https://app.example.com/callback"]
  post_logout_redirect_uris = ["https://app.example.com/signed-out"]
  scopes                    = [ohauthcat_oauth_scope.invoices_read.name]
}

resource "ohauthcat_trusted_token_issuer" "partner" {
  issuer     = "https://idp.partner.example"
  jwks_url   = "https://idp.partner.example/.well-known/jwks.json"
  audiences  = ["https://api.example.com"]
  algorithms = ["RS256"]
}

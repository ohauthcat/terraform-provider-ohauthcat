data "ohauthcat_connection" "okta" {
  id = "conn_01J9Z3K5V7W8X9Y0Z1A2B3C4D5"
}

# Give these to an IdP application managed in another provider.
output "acs_urls" {
  value = data.ohauthcat_connection.okta.acs_urls
}

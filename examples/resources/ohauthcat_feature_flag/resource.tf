resource "ohauthcat_feature_flag" "new_checkout" {
  key     = "new-checkout"
  name    = "New checkout"
  kind    = "boolean"
  enabled = true
}

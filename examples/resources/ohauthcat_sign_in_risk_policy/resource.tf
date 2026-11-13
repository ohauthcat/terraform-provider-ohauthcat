resource "ohauthcat_sign_in_risk_policy" "this" {
  min_score = 70
  action    = "step_up"
  reasons   = ["impossible_travel", "new_country"]
}

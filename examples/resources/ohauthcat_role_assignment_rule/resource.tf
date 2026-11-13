resource "ohauthcat_role_assignment_rule" "admins" {
  organization_id = ohauthcat_organization.acme.id
  kind            = "group"
  match           = { idp_group = "App Admins" }
  role            = "admin"
  priority        = 10

  condition = {
    action = "deny"
    expression = jsonencode({
      kind      = "leaf"
      attribute = "email.domain"
      operator  = "equals"
      values    = ["contractors.acme.com"]
    })
  }
}

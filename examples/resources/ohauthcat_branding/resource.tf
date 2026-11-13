# Branding is one object per environment: declare a single ohauthcat_branding.
resource "ohauthcat_branding" "this" {
  app_name    = "Acme"
  radius      = 8
  privacy_url = "https://example.com/privacy"
  terms_url   = "https://example.com/terms"

  light = { primary = "#4f46e5" }
  dark  = { primary = "#818cf8" }

  # Optional: separate branding sets for the setup portal, consent screen and
  # emails. Email colors need the Business plan or above; each color has a
  # light and a dark value, and the API refuses a set below WCAG AA contrast.
  surfaces = jsonencode({
    portal = { radius = 6, light = { primary = "#1a73e8" } }
    email = {
      font = "serif"
      colors = {
        card_background = { light = "#ffffff", dark = "#101826" }
        text            = { light = "#111827", dark = "#f3f4f6" }
        accent          = { light = "#1d4ed8", dark = "#60a5fa" }
      }
    }
  })
}

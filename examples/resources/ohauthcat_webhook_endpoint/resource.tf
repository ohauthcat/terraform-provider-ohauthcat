resource "ohauthcat_webhook_endpoint" "app" {
  url    = "https://app.example.com/webhooks/ohauthcat"
  events = ["connection.activated", "dsync.user.created", "dsync.user.deleted"]
}

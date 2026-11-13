resource "ohauthcat_bot_protection" "this" {
  captcha_mode     = "adaptive"
  captcha_provider = "managed"
  device_tracking  = true
  new_device_email = true
}

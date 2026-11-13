variable "datadog_api_key" {
  type      = string
  sensitive = true
}

resource "ohauthcat_log_stream" "datadog" {
  type     = "datadog"
  endpoint = "https://http-intake.logs.datadoghq.com/api/v2/logs"
  token    = var.datadog_api_key
}

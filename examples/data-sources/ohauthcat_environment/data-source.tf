data "ohauthcat_environment" "current" {}

output "environment_type" {
  value = data.ohauthcat_environment.current.type
}

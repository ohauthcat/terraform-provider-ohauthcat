resource "ohauthcat_directory_source" "rippling" {
  directory_id = ohauthcat_directory.rippling.id
  credentials = {
    api_token = var.rippling_api_token
  }
}

# Terraform 1.11 or later: the credentials are never stored in state.
# Bump credentials_wo_version to send new values.
resource "ohauthcat_directory_source" "sftp" {
  directory_id = ohauthcat_directory.sftp.id
  credentials_wo = {
    host                 = "sftp.acme.com"
    username             = "ohauthcat"
    host_key_fingerprint = var.sftp_host_key_fingerprint
    path                 = "/exports/people-*.csv"
  }
  credentials_wo_version = 1
  sync_interval_minutes  = 60
  depends_on             = [ohauthcat_directory_source_ssh_key.sftp]
}

# Gusto, BambooHR and Google Workspace connect by OAuth from the setup portal or the dashboard.
# Leave the credentials unset: Terraform then manages only the poll interval (PATCH).
# Apply it after the source is connected; until then the API answers 404.
resource "ohauthcat_directory_source" "gusto" {
  directory_id          = ohauthcat_directory.gusto.id
  sync_interval_minutes = 240
}

resource "ohauthcat_directory_source" "bamboohr" {
  directory_id          = ohauthcat_directory.bamboohr.id
  sync_interval_minutes = 60
}

# Google Workspace connects only by Connect Google from the setup portal or the
# dashboard; Terraform manages only the interval here, once it is connected.
resource "ohauthcat_directory_source" "google" {
  directory_id          = ohauthcat_directory.google.id
  sync_interval_minutes = 60
}

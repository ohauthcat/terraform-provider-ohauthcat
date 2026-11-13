# Generates the key pair OhAuthCat uses to sign in to the SFTP server.
# Install public_key for the SFTP user; replace the resource to rotate it.
resource "ohauthcat_directory_source_ssh_key" "sftp" {
  directory_id = ohauthcat_directory.sftp.id
}

output "sftp_public_key" {
  value = ohauthcat_directory_source_ssh_key.sftp.public_key
}

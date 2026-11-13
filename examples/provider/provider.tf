terraform {
  required_providers {
    ohauthcat = {
      source = "ohauthcat/ohauthcat"
    }
  }
}

# The API key is read from OHAUTHCAT_API_KEY when api_key is left out.
provider "ohauthcat" {}

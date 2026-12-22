terraform {
  required_providers {
    ringcentral = {
      source  = "smith-system/ringcentral"
      version = "~> 0.2"
    }
  }
}

# Credentials come from RC_APP_CLIENT_ID, RC_APP_CLIENT_SECRET and RC_USER_JWT.
provider "ringcentral" {}

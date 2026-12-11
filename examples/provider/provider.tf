terraform {
  required_providers {
    decionis = {
      source  = "decionis/decionis"
      version = "~> 0.2"
    }
  }
}

# Every argument is optional. Leave the credentials out and set them in the environment:
#   DECIONIS_API_KEY       organization API key with policy:read
#   DECIONIS_POLICY_TOKEN  delegated policy token with policy:authoring:read and
#                          policy:authoring:propose
#   DECIONIS_API_URL       API origin, when it is not https://api.decionis.com
provider "decionis" {}

# The same provider with every argument set. Pass credentials as sensitive variables, never as
# literals.
variable "decionis_api_key" {
  type      = string
  sensitive = true
  default   = null
}

variable "decionis_policy_token" {
  type      = string
  sensitive = true
  default   = null
}

provider "decionis" {
  alias         = "explicit"
  api_url       = "https://api.decionis.com"
  api_key       = var.decionis_api_key
  policy_token  = var.decionis_policy_token
  workspace_url = "https://decionis.com"
}

# A complete configuration: read what Decionis enforces, read the bundle key set, and propose
# the policy kept in policy.yaml beside this file.
#
#   export DECIONIS_API_KEY=...       # organization API key with policy:read
#   export DECIONIS_POLICY_TOKEN=...  # policy:authoring:read and policy:authoring:propose
#   terraform init && terraform apply
#
# Never commit either credential.

terraform {
  required_providers {
    decionis = {
      source  = "decionis/decionis"
      version = "~> 0.2"
    }
  }
}

# Credentials come from DECIONIS_API_KEY and DECIONIS_POLICY_TOKEN.
provider "decionis" {}

locals {
  policy = yamldecode(file("${path.module}/policy.yaml"))
}

# What Decionis enforces now.
data "decionis_active_policy" "current" {}

# The key set data planes verify bundles with.
data "decionis_policy_bundle_jwks" "bundles" {}

# Opens a proposal. A person accepts or rejects it in the Decionis workspace.
resource "decionis_policy_proposal" "payments" {
  policy_id   = local.policy.policy.id
  environment = local.policy.policy.environment
  content     = jsonencode(local.policy.content)
  rationale   = local.policy.rationale
}

output "active_policy_version" {
  value = data.decionis_active_policy.current.policy_version
}

output "bundle_key_ids" {
  value = data.decionis_policy_bundle_jwks.bundles.kids
}

output "review_at" {
  value = decionis_policy_proposal.payments.workspace_url
}

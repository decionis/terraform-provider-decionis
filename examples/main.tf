terraform {
  required_providers {
    decionis = {
      source = "decionis/decionis"
    }
  }
}

# Credentials come from DECIONIS_API_KEY and DECIONIS_POLICY_TOKEN. Never commit them.
provider "decionis" {}

locals {
  policy = yamldecode(file("${path.module}/../../../apps/cli/examples/policy-as-code/policy.yaml"))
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

output "review_at" {
  value = decionis_policy_proposal.payments.workspace_url
}

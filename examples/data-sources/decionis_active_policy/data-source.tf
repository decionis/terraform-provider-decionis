# Needs DECIONIS_API_KEY: an organization API key with policy:read, for an organization
# licensed for the edge evaluator.
data "decionis_active_policy" "current" {}

locals {
  active_rules = jsondecode(data.decionis_active_policy.current.rules_json)
}

output "active_policy_version" {
  value = data.decionis_active_policy.current.policy_version
}

# Warn on plan and apply when the active policy no longer escalates large payments. Use a
# postcondition in a lifecycle block instead to stop the run.
check "large_payments_escalate" {
  assert {
    condition     = contains(data.decionis_active_policy.current.rule_ids, "escalate-large")
    error_message = "The active Decionis policy has no escalate-large rule."
  }
}

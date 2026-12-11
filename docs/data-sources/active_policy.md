---
page_title: "decionis_active_policy Data Source - Decionis"
subcategory: ""
description: |-
  Reads the rules of the policy bundle Decionis enforces now. Signs nothing and records no bundle issuance.
---

# decionis_active_policy (Data Source)

The policy Decionis enforces now: the rules of the active policy bundle, from `GET /v1/edge/policy-bundles/current/rules`. It reads the bundle the signed issuance route would issue now. Reading signs nothing and records no bundle issuance, so a `terraform plan` leaves no issuance in the workspace's audit trail. Use the rules to inspect or check policy in Terraform. Data planes do not load them: they fetch the signed bundle themselves and verify it against `decionis_policy_bundle_jwks`.

Takes no arguments. Needs the provider `api_key`: an organization API key with `policy:read`, for an organization licensed for the edge evaluator. Without the entitlement Decionis answers `403 EDGE_EVALUATOR_NOT_ENTITLED`.

## Example Usage

```terraform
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
```

## Argument Reference

This data source takes no arguments.

## Attribute Reference

In addition to any arguments above, these attributes are exported:

- `bundle_id` (String) The active bundle's id.
- `core_abi` (Number) The oldest edge module ABI that can read the bundle.
- `policy_version` (String) The active policy version: the version of the bundle Decionis would issue now.
- `rule_ids` (List of String) The `rule_id` of each rule, in bundle order. A rule without a `rule_id` is left out.
- `rules_json` (String) The active bundle's rules as a JSON array, in bundle order, or `[]` when it holds none. Decode it with `jsondecode()`. It is unsigned: an edge module cannot load it.

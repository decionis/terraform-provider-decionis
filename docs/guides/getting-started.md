---
page_title: "Getting started"
subcategory: ""
description: |-
  Get the two Decionis credentials, read the active policy and open your first policy proposal.
---

# Getting started

This guide takes you from an empty directory to a policy proposal waiting for review in the
Decionis workspace. It uses two credentials:

| Credential | Scopes | For |
| --- | --- | --- |
| Organization API key | `policy:read` | Reading the active policy (`decionis_active_policy`). |
| Delegated policy token, or a policy CI key | `policy:authoring:read`, `policy:authoring:propose` | Opening proposals (`decionis_policy_proposal`). |

`decionis_policy_bundle_jwks` needs neither. You only need the credential for what you use.

## Before you start

- Terraform 1.0 or later (the provider speaks plugin protocol 6).
- A Decionis workspace. See the [Decionis quickstart](https://docs.decionis.com/quickstart).
- To read the active policy: an organization licensed for the edge evaluator. Without it,
  Decionis answers `403 EDGE_EVALUATOR_NOT_ENTITLED`.
- To propose: a workspace policy in the `DRAFT` state, and your policy role on it.

## 1. Get an organization API key (`policy:read`)

A workspace administrator issues organization API keys with the workspace's admin key. Give the
key Terraform uses only `policy:read`:

```sh
curl -X POST "https://api.decionis.com/v1/orgs/$DECIONIS_ORG_ID/api-keys" \
  -H "Authorization: Bearer $DECIONIS_WORKSPACE_ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"terraform-policy-read","role":"MEMBER","scopes":["policy:read"],"provision_default_policy":false}'
```

The raw key is shown once. Store it in your secret store. See
[Authentication](https://docs.decionis.com/auth) in the Decionis docs for the key model.

## 2. Get a delegated policy token (`policy:authoring:read`, `policy:authoring:propose`)

Proposals are made on behalf of a person, so they need a credential tied to one:

- **A delegated policy token.** An OAuth access token a person grants to a client the workspace
  has approved, with the `policy:authoring:read` and `policy:authoring:propose` scopes. It lasts
  one hour, so mint it just before `terraform apply`.
- **A policy CI key**, where your workspace has them enabled. A workspace owner or admin mints it
  for CI. It acts as that person, carries exactly the authoring scopes (`policy:authoring:read`,
  `policy:authoring:propose` and `policy:ci`), and lasts 1 to 90 days.

Either one goes in `DECIONIS_POLICY_TOKEN`. Neither can accept, approve, publish or activate a
policy.

## 3. Set the environment

```sh
export DECIONIS_API_KEY="<organization API key>"
export DECIONIS_POLICY_TOKEN="<delegated policy token>"
# Only if you use another Decionis API origin:
# export DECIONIS_API_URL="https://api.decionis.com"
```

!> Never commit either credential, and never write it as a literal in your configuration. In CI,
read both from protected secrets that pull requests from forks cannot see.

## 4. Read the active policy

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

Run `terraform plan`. The data source reads the rules of the bundle Decionis would issue now.
Reading signs nothing and records no bundle issuance, so a plan leaves no issuance in the
workspace's audit trail. The `check` block warns you when a rule you rely on is gone.

## 5. Open a proposal

Keep the policy in a file in your repository, in the `decionis.policy-code/1` format the Decionis
CLI uses, and propose its `content`:

```terraform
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
```

`policy.yaml` beside it holds the policy id, its environment, the rationale and the full candidate
`PolicyContent`. This configuration reads the active policy too, so it replaces the snippet from
step 4.

Run `terraform apply`. The provider reads the policy's current revision, proposes the candidate
against it, and stores the proposal id and the review link. The `review_at` output is where a
person reviews the proposal and accepts or rejects it.

-> Nothing changes in Decionis until a person accepts the proposal. Read the
[propose-only workflow](/providers/decionis/decionis/latest/docs/guides/propose-only-workflow) for what happens on later applies and on
`terraform destroy`.

## Errors you may see

| Answer | Meaning |
| --- | --- |
| `reading the active policy needs api_key` | `DECIONIS_API_KEY` is not set. |
| `reading and proposing a policy need policy_token` | `DECIONIS_POLICY_TOKEN` is not set. |
| `Decionis answered 401 ...` | The credential is wrong or expired. Mint a new delegated token. |
| `Decionis answered 403 EDGE_EVALUATOR_NOT_ENTITLED` | The organization is not licensed for the edge evaluator. |
| `Decionis answered 409 POLICY_PROPOSAL_STALE` | The policy is not in `DRAFT`, or it changed while the proposal was made. |

---
page_title: "Provider: Decionis"
description: |-
  Read the policy Decionis enforces and open policy proposals from Terraform. A person accepts or rejects each proposal in the Decionis workspace.
---

# Decionis Provider

[Decionis](https://decionis.com) decides whether an agent's or a workflow's action may run, against
the policy a workspace publishes, and keeps signed evidence of each decision. The Decionis provider
brings that policy into Terraform:

- **Read what Decionis enforces now** with [`decionis_active_policy`](/providers/decionis/decionis/latest/docs/data-sources/active_policy):
  the rules of the active policy bundle, to inspect them, or to warn in a plan with a `check`
  block when a rule you rely on is missing.
- **Verify signed bundles** with [`decionis_policy_bundle_jwks`](/providers/decionis/decionis/latest/docs/data-sources/policy_bundle_jwks):
  the public key set data planes pin when they verify policy bundles offline.
- **Propose policy as code** with [`decionis_policy_proposal`](/providers/decionis/decionis/latest/docs/resources/policy_proposal): keep a
  policy in your repository and open a proposal for it on `terraform apply`.

!> The provider can never accept, approve, publish or activate a policy. A proposal changes nothing
until a person accepts it in the Decionis workspace. See the
[propose-only workflow](/providers/decionis/decionis/latest/docs/guides/propose-only-workflow).

Learn more in the [Decionis docs](https://docs.decionis.com): the
[quickstart](https://docs.decionis.com/quickstart), [authentication](https://docs.decionis.com/auth),
the [policy spec](https://docs.decionis.com/policy-spec) and
[edge enforcement](https://docs.decionis.com/edge-enforcement). New to the provider? Start with
[Getting started](/providers/decionis/decionis/latest/docs/guides/getting-started).

## Example Usage

```terraform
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
```

## Authentication

The provider uses two credentials, one for each kind of call. Each is optional: configure only
the one the resources and data sources you use need.

| Credential | Argument | Environment variable | Scopes | Used by |
| --- | --- | --- | --- | --- |
| Organization API key | `api_key` | `DECIONIS_API_KEY` | `policy:read` | `decionis_active_policy` |
| Delegated policy token, or a policy CI key | `policy_token` | `DECIONIS_POLICY_TOKEN` | `policy:authoring:read`, `policy:authoring:propose` | `decionis_policy_proposal` |
| None | | | | `decionis_policy_bundle_jwks` |

An argument that is unset or empty falls back to its environment variable. `api_url` falls back to
`DECIONIS_API_URL`, then `https://api.decionis.com`. `workspace_url` has no environment variable.

`decionis_active_policy` also needs the organization to be licensed for the edge evaluator.
Otherwise Decionis answers `403 EDGE_EVALUATOR_NOT_ENTITLED`.

~> A delegated policy token lasts one hour. Mint it just before `terraform apply`.

!> Keep credentials in the environment or in your CI secret store. Never commit them, and never
write them as literals in configuration: Terraform redacts sensitive arguments in plan output, but
values written in configuration stay in your files and saved plans.

## Argument Reference

### Optional

- `api_key` (String, Sensitive) Organization API key with the `policy:read` scope. Only `decionis_active_policy` uses it, and the organization also needs the edge evaluator entitlement. Defaults to the `DECIONIS_API_KEY` environment variable. Sensitive: Terraform redacts it in plan output. A value written in configuration or passed as a variable is kept in your files and saved plans, so prefer the environment variable.
- `api_url` (String) Decionis API origin. A trailing `/` or `/v1` is ignored. Defaults to the `DECIONIS_API_URL` environment variable, then `https://api.decionis.com`.
- `policy_token` (String, Sensitive) Delegated policy token with the `policy:authoring:read` and `policy:authoring:propose` scopes, or a policy CI key. Only `decionis_policy_proposal` uses it. A delegated policy token lasts one hour, so mint it just before `terraform apply`. Defaults to the `DECIONIS_POLICY_TOKEN` environment variable. Sensitive: Terraform redacts it in plan output. Prefer the environment variable to a value in configuration.
- `workspace_url` (String) Decionis workspace origin the provider builds proposal review links from. Defaults to `https://decionis.com`. Unlike the other arguments, it has no environment variable.

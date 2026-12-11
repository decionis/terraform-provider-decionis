---
page_title: "decionis_policy_proposal Resource - Decionis"
subcategory: ""
description: |-
  Opens a proposal to change a Decionis workspace policy. A person accepts or rejects it in the Decionis workspace; Terraform can never accept, approve, publish or activate a policy.
---

# decionis_policy_proposal (Resource)

A proposal to change a workspace policy. Creating it reads the policy's current revision (`policy:authoring:read`) and proposes `content` against it (`policy:authoring:propose`), through `POST /v1/public/policy-worktools/call`. A person accepts or rejects the proposal in the Decionis workspace. The resource can never accept, approve, publish or activate a policy.

Needs the provider `policy_token`. Decionis accepts proposals only for a policy in the `DRAFT` state, against its current revision; otherwise it answers `409 POLICY_PROPOSAL_STALE`.

- **Changes.** Every argument forces a new proposal. The resource is never updated in place.
- **Refresh.** The provider does not read the proposal back. Its attributes describe the proposal as it was created.
- **Destroy.** `terraform destroy`, or a replacement, removes the proposal from Terraform state only. The proposal stays in Decionis; reject it in the workspace if it should not go ahead.
- **Retries.** The request id is derived from every input of the request: the policy and its environment, the base revision, the candidate and the rationale. Decionis replays a repeated request, so applying the same inputs against the same revision again returns the same proposal. Any changed input, the rationale included, is a new proposal.
- **Import.** Not supported.

## Example Usage

```terraform
# Needs DECIONIS_POLICY_TOKEN: a delegated policy token with policy:authoring:read and
# policy:authoring:propose. Creating the resource opens a proposal; a person accepts or rejects
# it in the Decionis workspace.
resource "decionis_policy_proposal" "payments" {
  policy_id   = "00000000-0000-4000-8000-000000000001" # placeholder: your policy id
  environment = "sandbox"
  rationale   = "Payments from agents follow the treasury limits."

  # The full candidate PolicyContent. Build it with jsonencode() so formatting never forces a
  # new proposal.
  content = jsonencode({
    schemaVersion  = 1
    title          = "Agent payments"
    domain         = "payments"
    purpose        = "Decide which payments an agent may send on its own."
    businessUnit   = "Treasury"
    jurisdictions  = []
    classification = "INTERNAL"
    impact         = "HIGH"
    effectiveFrom  = null
    effectiveTo    = null
    clauses = [{
      id            = "limits"
      text          = "Payments of 10,000 or more need the CFO."
      citationIds   = []
      ruleIds       = ["escalate-large"]
      disposition   = "ENCODED"
      justification = null
    }]
    citations = []
    sources   = []
    encoded = {
      format = "decionis.protocol/v1"
      document = {
        rules = [{
          rule_id         = "escalate-large"
          name            = "ESCALATE-LARGE"
          decision_domain = "*"
          when            = { field = "amount", operator = "GTE", value = 10000 }
          then            = { action = "ESCALATE", assignee_role = "CFO" }
          enabled         = true
          priority        = 200
        }]
      }
    }
    base          = null
    inputSchema   = null
    referenceData = []
    engineVersion = null
    extensions    = []
  })
}

# Where a person reviews the proposal.
output "review_at" {
  value = decionis_policy_proposal.payments.workspace_url
}
```

## Argument Reference

### Required

- `content` (String) The full candidate `PolicyContent` document as JSON, for example `jsonencode(yamldecode(file("policy.yaml")).content)`. The provider checks that it is JSON when it creates the proposal, and Decionis validates it as it validates any proposal. Changing it forces a new proposal, even when only the formatting changes, so build it with `jsonencode()`.
- `environment` (String) The policy's environment: `sandbox` or `production`. Decionis rejects any other value. Changing it forces a new proposal.
- `policy_id` (String) The id of the workspace policy to propose a change to. The policy must be in the `DRAFT` state. Changing it forces a new proposal.
- `rationale` (String) Why the change is proposed, 1 to 2000 characters. Reviewers see it in the workspace. Changing it forces a new proposal, even when nothing else changed.

## Attribute Reference

In addition to any arguments above, these attributes are exported:

- `candidate_digest` (String) The digest Decionis recorded for the candidate content.
- `id` (String) The proposal id Decionis assigned.
- `request_id` (String) The idempotency id the proposal was sent with. It is derived from `policy_id`, `environment`, `revision_id`, the candidate `content` and the trimmed `rationale`, so a retried apply records one proposal. It is set when the proposal is created and never recomputed.
- `revision_id` (String) The policy revision the proposal was made against: the policy's current revision when the proposal was created.
- `status` (String) The proposal's status when it was created, usually `PROPOSED`. The provider does not refresh it: an acceptance or rejection in the workspace does not show here.
- `workspace_url` (String) Where a person reviews the proposal and accepts or rejects it: the provider `workspace_url` joined with the path Decionis returned.

## Import

Import is not supported. A proposal is a record in Decionis: open a new one with this resource, and
review existing ones in the Decionis workspace.

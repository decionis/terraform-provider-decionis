---
page_title: "Propose-only workflow"
subcategory: ""
description: |-
  Terraform proposes policy changes; a person accepts them in the Decionis workspace. What apply, refresh, replacement and destroy do to a proposal.
---

# Propose-only workflow

The Decionis provider opens policy proposals. It cannot accept, approve, publish or activate a
policy, and no configuration, credential or future argument changes that:

- The provider sends only two policy operations, `read` and `propose`. A test in the provider
  (`internal/provider/propose_only_test.go`) fails the build if its code ever reaches a decision,
  approval, publication or activation route, or any other policy operation.
- The credentials it uses cannot do it either. A delegated policy token or a policy CI key carries
  the authoring scopes only. Accepting, rejecting, approving and activating a policy take a person's
  signed session in the Decionis workspace.

!> A proposal changes nothing that Decionis enforces. The policy changes only when a person
accepts the proposal in the Decionis workspace, and it reaches enforcement only through the
workspace's own review and release steps.

## The lifecycle of a proposal

| Terraform step | What the provider does | What happens in Decionis |
| --- | --- | --- |
| `terraform apply`, new resource | Reads the policy's current revision, then proposes `content` against it. | A proposal is recorded for the `DRAFT` policy and waits for review. |
| `terraform plan` or refresh | Nothing. It keeps the recorded attributes and does not call Decionis. | Nothing. |
| A person accepts or rejects the proposal | | The policy changes, or does not. Terraform does not see the outcome: `status` keeps the status at creation. |
| Any argument changes | Plans a replacement: forgets the old proposal, then proposes again. | A new proposal is recorded. The old one stays, still open for review. |
| `terraform destroy` | Removes the proposal from state and warns that it stays in Decionis. It calls nothing. | Nothing. The proposal stays for a person to accept or reject. |

~> `terraform destroy` does not withdraw or reject a proposal. If it should not go ahead, reject
it in the Decionis workspace. The `workspace_url` attribute links to it.

## Retries and repeated applies

The request id is derived from every input of the request: the policy id and its environment, the
revision the proposal is made against, the candidate content and the rationale (trimmed). Decionis
replays a request it has already recorded instead of recording it twice:

- **A retried apply** after a timeout or a lost connection records one proposal.
- **Proposing the same inputs again** against the same revision, for example after
  `terraform destroy` and `terraform apply`, returns the proposal already recorded, whatever its
  outcome in the workspace.
- **Any changed input** is a new proposal: a new candidate, a new rationale, or the same inputs
  after the policy moved to a newer revision. The earlier proposal stays open for review.
- **The request id is recorded once**, when the proposal is created. Plans and refreshes never
  recompute it, so a proposal already in state is not replaced when a provider release changes
  how the id is derived.

-> Build `content` with `jsonencode()`. The provider compares `content` as text, so reformatting a
hand-written JSON string forces a new proposal even though Decionis would record the same
candidate.

## A typical pipeline

1. On a pull request, run `terraform plan`. `decionis_active_policy` shows what Decionis enforces
   now, and `check` blocks or postconditions catch a missing rule. The plan does not call the proposal API.
2. On merge, run `terraform apply` with a fresh delegated policy token or a policy CI key. The
   apply opens the proposal and prints its `workspace_url`.
3. A person reviews the proposal in the Decionis workspace and accepts or rejects it.
4. Data planes pick up the next signed bundle themselves and verify it with the keys from
   `decionis_policy_bundle_jwks`.

See [Getting started](/providers/decionis/decionis/latest/docs/guides/getting-started) for the credentials, and the
[Decionis policy spec](https://docs.decionis.com/policy-spec) for what a policy holds.

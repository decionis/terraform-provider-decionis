# Terraform provider for Decionis

Read the policy Decionis enforces, and open policy proposals from Terraform.

Creating a `decionis_policy_proposal` opens a proposal. It changes nothing: a person accepts or
rejects it in the Decionis workspace. The provider cannot accept, approve, publish or activate a
policy, and a test (`internal/provider/propose_only_test.go`) checks that it never gains a way to.

Build the provider from this repository and use the local installation instructions below.

## What it provides

| Name                          | Kind        | Calls                                                           | Credential                                                             |
| ----------------------------- | ----------- | --------------------------------------------------------------- | ---------------------------------------------------------------------- |
| `decionis_policy_proposal`    | resource    | `POST /v1/public/policy-worktools/call`: `read`, then `propose` | `policy_token`: `policy:authoring:read` and `policy:authoring:propose` |
| `decionis_active_policy`      | data source | `GET /v1/edge/policy-bundles/current/rules`                     | `api_key`: `policy:read`, and the edge evaluator entitlement           |
| `decionis_policy_bundle_jwks` | data source | `GET /.well-known/decionis-policy-bundle-jwks.json`             | none                                                                   |

- **Proposals.** Any change to a proposal's inputs replaces it, which means a new proposal.
  `terraform destroy` stops tracking a proposal, but the proposal stays in Decionis. Reject it in
  the workspace if it should not go ahead. A retried apply sends the same request id, so Decionis
  records one proposal.
- **The active policy.** The data source reads the rules of the bundle Decionis would issue now.
  The rules route signs nothing and records no bundle issuance, so a `terraform plan` leaves no
  trace in the issuance record. Its answer cannot be loaded by an edge module: data planes fetch
  the signed bundle themselves and verify it with `decionis_policy_bundle_jwks`.

## Configure

```hcl
provider "decionis" {
  # All optional. Each defaults to its environment variable.
  api_url       = "https://api.decionis.com"   # DECIONIS_API_URL
  api_key       = var.decionis_api_key         # DECIONIS_API_KEY
  policy_token  = var.decionis_policy_token    # DECIONIS_POLICY_TOKEN
  workspace_url = "https://decionis.com"
}
```

See [examples/main.tf](examples/main.tf). A delegated policy token lasts one hour, so mint it just
before `terraform apply`.

## Build and test

```sh
go vet ./...
go test ./...
go build -o terraform-provider-decionis
```

The tests use the plugin protocol against a fake Decionis (`internal/fakedecionis`). They do not
need Terraform or the network.

To try a local build, add this to `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides { "decionis/decionis" = "/path/to/providers/terraform" }
  direct {}
}
```

The provider is licensed under Apache-2.0, like the policy kernel.

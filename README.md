# Terraform provider for Decionis

[Decionis](https://decionis.com) decides whether an agent's or a workflow's action may run, against
the policy a workspace publishes. This provider brings that policy into Terraform:

- **`decionis_active_policy`** (data source) reads the rules Decionis enforces now.
- **`decionis_policy_bundle_jwks`** (data source) reads the public key set policy bundles are
  signed with, for data planes that verify bundles offline.
- **`decionis_policy_proposal`** (resource) opens a proposal to change a workspace policy.

The provider is propose-only. A person accepts or rejects each proposal in the Decionis workspace;
the provider can never accept, approve, publish or activate a policy, and a test
(`internal/provider/propose_only_test.go`) fails the build if it ever gains a way to.

Documentation: [registry.terraform.io/providers/decionis/decionis](https://registry.terraform.io/providers/decionis/decionis/latest/docs),
with a [getting started](https://registry.terraform.io/providers/decionis/decionis/latest/docs/guides/getting-started)
guide and the [propose-only workflow](https://registry.terraform.io/providers/decionis/decionis/latest/docs/guides/propose-only-workflow).
Decionis itself is documented at [docs.decionis.com](https://docs.decionis.com).

## Install

```hcl
terraform {
  required_providers {
    decionis = {
      source  = "decionis/decionis"
      version = "~> 0.2"
    }
  }
}
```

## Example

```hcl
# Credentials come from the environment:
#   DECIONIS_API_KEY       organization API key with policy:read
#   DECIONIS_POLICY_TOKEN  delegated policy token with policy:authoring:read and policy:authoring:propose
provider "decionis" {}

locals {
  policy = yamldecode(file("${path.module}/policy.yaml"))
}

# What Decionis enforces now.
data "decionis_active_policy" "current" {}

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
```

The complete example, with its `policy.yaml`, is in [examples/complete](examples/complete). Never
commit a credential.

## Build and test

You need Go (the version in `go.mod`). Generating the docs also needs Terraform on `PATH`.

```sh
go build -o terraform-provider-decionis
go vet ./...
go test ./...
```

The tests drive the provider over the plugin protocol against a fake Decionis
(`internal/fakedecionis`). They need neither Terraform nor the network.

To try a local build, add this to `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides { "decionis/decionis" = "/path/to/terraform-provider-decionis" }
  direct {}
}
```

### Documentation

`docs/` is the Terraform Registry documentation. It is generated: edit the schema descriptions in
`internal/provider`, the templates in `templates/` and the examples in `examples/`, then run

```sh
go generate ./...
```

That formats `examples/` and runs [`tfplugindocs`](https://github.com/hashicorp/terraform-plugin-docs),
pinned in `tools/go.mod`. Commit the result: CI fails when `docs/` is out of date. The Registry
shows the docs of each released version, so a docs change reaches it with the next release.

## Releasing

The source lives in `decionis/Decionis` under `providers/terraform`. The Terraform Registry reads
the public mirror [`decionis/terraform-provider-decionis`](https://github.com/decionis/terraform-provider-decionis),
which no one edits directly:

- A push to `master` that changes `providers/terraform` syncs the whole directory to the mirror's
  `main` (`.github/workflows/terraform-provider-mirror.yml` in `decionis/Decionis`). The mirror's
  `.decionis-source` names the commit and tree it came from. If the mirror was changed directly,
  the sync fails rather than overwrite it.
- A tag `terraform-provider/vX.Y.Z` on a `master` commit syncs that commit and tags the mirror
  `vX.Y.Z`. The tag starts `.github/workflows/release.yml` in the mirror. GoReleaser
  (`.goreleaser.yml`) builds a zip per OS and architecture, writes the `SHA256SUMS`, signs them
  with the release GPG key, adds the manifest (`terraform-registry-manifest.json`, plugin protocol
  6.0) and publishes a GitHub release. The Registry picks it up from there.

```sh
git tag terraform-provider/vX.Y.Z origin/master
git push origin terraform-provider/vX.Y.Z
```

The one-time setup and what to do when a sync fails are in `docs/runbooks/TerraformProviderRelease.md`
in `decionis/Decionis`.

The provider is licensed under Apache-2.0, like the policy kernel.

---
page_title: "decionis_policy_bundle_jwks Data Source - Decionis"
subcategory: ""
description: |-
  Reads the public key set Decionis signs policy bundles with. Needs no credentials.
---

# decionis_policy_bundle_jwks (Data Source)

The public key set Decionis signs policy bundles with, from `GET /.well-known/decionis-policy-bundle-jwks.json`. Data planes that verify bundles offline pin these keys.

Takes no arguments and needs no credentials: it sends neither `api_key` nor `policy_token`.

## Example Usage

```terraform
# Needs no credentials.
data "decionis_policy_bundle_jwks" "bundles" {}

# Hand the key set to a data plane that verifies signed policy bundles offline.
output "policy_bundle_jwks" {
  value = data.decionis_policy_bundle_jwks.bundles.keys_json
}

output "policy_bundle_key_ids" {
  value = data.decionis_policy_bundle_jwks.bundles.kids
}
```

## Argument Reference

This data source takes no arguments.

## Attribute Reference

In addition to any arguments above, these attributes are exported:

- `keys_json` (String) The key set document exactly as served, as JSON. Decode it with `jsondecode()`.
- `kids` (List of String) The key ids (`kid`), in the order the key set lists them.

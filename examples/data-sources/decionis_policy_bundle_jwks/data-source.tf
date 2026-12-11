# Needs no credentials.
data "decionis_policy_bundle_jwks" "bundles" {}

# Hand the key set to a data plane that verifies signed policy bundles offline.
output "policy_bundle_jwks" {
  value = data.decionis_policy_bundle_jwks.bundles.keys_json
}

output "policy_bundle_key_ids" {
  value = data.decionis_policy_bundle_jwks.bundles.kids
}

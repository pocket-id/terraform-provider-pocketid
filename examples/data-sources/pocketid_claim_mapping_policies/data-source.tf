data "pocketid_claim_mapping_policies" "all" {}

# The name of the policy that clients without a policy of their own follow
output "default_policy" {
  value = one([
    for policy in data.pocketid_claim_mapping_policies.all.claim_mapping_policies : policy.name
    if policy.is_default
  ])
}

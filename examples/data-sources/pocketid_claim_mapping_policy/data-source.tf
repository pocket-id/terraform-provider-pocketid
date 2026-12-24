# Look up a policy by its name
data "pocketid_claim_mapping_policy" "roles" {
  name = "Roles in the access token"
}

# Put a client on a policy that is managed somewhere else
resource "pocketid_client" "shop" {
  name                    = "Shop"
  callback_urls           = ["https://shop.example.com/callback"]
  claim_mapping_policy_id = data.pocketid_claim_mapping_policy.roles.id
}

# Start from the claims of the built-in policy and add one
data "pocketid_claim_mapping_policy" "built_in" {
  id = "00000000-0000-0000-0000-000000000000"
}

resource "pocketid_claim_mapping_policy" "extended" {
  name = "Built-in claims and tenant"

  claim_mappings = merge(data.pocketid_claim_mapping_policy.built_in.claim_mappings, {
    "tenant" = {
      source_type  = "static"
      source_value = "example"
      scopes       = ["openid"]
      access_token = true
    }
  })
}

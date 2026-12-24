resource "pocketid_claim_mapping_policy" "roles" {
  name = "Roles in the access token"

  claim_mappings = {
    # A field of the user
    "email" = {
      source_type  = "user_field"
      source_value = "email"
      scopes       = ["email"]
      id_token     = true
      user_info    = true
    }
    "roles" = {
      source_type  = "user_field"
      source_value = "groups"
      scopes       = ["groups"]
      access_token = true
      id_token     = true
    }

    # The value of a custom claim of the user or one of their groups
    "department" = {
      source_type  = "custom_claim"
      source_value = "department"
      scopes       = ["profile"]
      id_token     = true
    }

    # The same value for every user
    "tenant" = {
      source_type  = "static"
      source_value = "example"
      scopes       = ["openid"]
      access_token = true
    }

    # Every other custom claim under its own name
    "*" = {
      source_type  = "custom_claim"
      source_value = "*"
      scopes       = ["profile"]
      user_info    = true
    }
  }
}

# Put a client on the policy
resource "pocketid_client" "shop" {
  name                    = "Shop"
  callback_urls           = ["https://shop.example.com/callback"]
  claim_mapping_policy_id = pocketid_claim_mapping_policy.roles.id
}

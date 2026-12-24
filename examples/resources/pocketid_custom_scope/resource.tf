resource "pocketid_custom_scope" "kubernetes" {
  key         = "kubernetes"
  name        = "Kubernetes role"
  description = "Share your Kubernetes role with this app"
  icon        = "shield-user"

  # Lets Terraform update the policy that uses the scope before it deletes the scope
  lifecycle {
    create_before_destroy = true
  }
}

# Release a claim with the scope
resource "pocketid_claim_mapping_policy" "kubernetes" {
  name = "Kubernetes"

  claim_mappings = {
    "k8s_role" = {
      source_type  = "custom_claim"
      source_value = "k8s_role"
      scopes       = [pocketid_custom_scope.kubernetes.key]
      id_token     = true
    }
  }
}

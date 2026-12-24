data "pocketid_custom_scopes" "all" {}

# The keys of the custom scopes that no policy uses
output "unused_scopes" {
  value = [
    for scope in data.pocketid_custom_scopes.all.custom_scopes : scope.key
    if length(scope.policies) == 0
  ]
}

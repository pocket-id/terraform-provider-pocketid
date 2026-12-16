data "pocketid_apis" "all" {}

# The ID of each API by the URI that identifies it
output "api_ids" {
  value = {
    for api in data.pocketid_apis.all.apis :
    api.resource => api.id
  }
}

# The APIs that every metadata document client may use
output "cimd_apis" {
  value = [
    for api in data.pocketid_apis.all.apis : api.name
    if api.allow_cimd_clients
  ]
}

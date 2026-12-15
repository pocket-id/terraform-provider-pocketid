resource "pocketid_api" "orders" {
  name     = "Orders API"
  resource = "https://api.example.com/orders"

  permissions = {
    "orders:read"  = { name = "Read orders" }
    "orders:write" = { name = "Manage orders" }
  }
}

# A web app that calls the API for the user who is signed in
resource "pocketid_client" "shop" {
  name          = "Shop"
  callback_urls = ["https://shop.example.com/callback"]
}

resource "pocketid_api_client_access" "shop" {
  api_id    = pocketid_api.orders.id
  client_id = pocketid_client.shop.id

  user_delegated_permissions = ["orders:read", "orders:write"]
}

# A backend service that calls the API as itself with the client credentials grant
resource "pocketid_client" "billing" {
  name          = "Billing Service"
  callback_urls = []
}

resource "pocketid_api_client_access" "billing" {
  api_id    = pocketid_api.orders.id
  client_id = pocketid_client.billing.id

  client_permissions = ["orders:read"]
}

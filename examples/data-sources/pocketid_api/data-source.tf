# Look up an API by the URI that identifies it
data "pocketid_api" "orders" {
  resource = "https://api.example.com/orders"
}

# Look up an API by its ID
data "pocketid_api" "by_id" {
  id = "3654a746-35d4-4321-ac61-0bdcff2b4055"
}

# Let a client request tokens for an API that is managed somewhere else
resource "pocketid_client" "shop" {
  name          = "Shop"
  callback_urls = ["https://shop.example.com/callback"]
}

resource "pocketid_api_client_access" "shop" {
  api_id    = data.pocketid_api.orders.id
  client_id = pocketid_client.shop.id

  user_delegated_permissions = ["orders:read"]
}

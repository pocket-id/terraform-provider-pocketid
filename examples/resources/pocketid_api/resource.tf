# An API with the permissions clients can request as scopes
resource "pocketid_api" "orders" {
  name     = "Orders API"
  resource = "https://api.example.com/orders"

  permissions = {
    "orders:read" = {
      name        = "Read orders"
      description = "See your orders and their status"
      icon        = "cart"
    }
    "orders:write" = {
      name        = "Manage orders"
      description = "Place and cancel orders for you"
    }
  }
}

# An API that every client registered through a Client ID Metadata Document may use,
# for example an MCP server that AI assistants connect to
resource "pocketid_api" "mcp" {
  name               = "MCP Server"
  resource           = "https://mcp.example.com"
  allow_cimd_clients = true

  permissions = {
    "notes:read" = {
      name                     = "Read notes"
      allowed_for_cimd_clients = true
    }
    "notes:delete" = {
      name = "Delete notes"
    }
  }
}

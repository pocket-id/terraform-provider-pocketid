//go:build acc
// +build acc

package provider_test

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccResourceAPIClientAccess_basic(t *testing.T) {
	resourceName := "pocketid_api_client_access.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")

	var grantPath string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Each kind of token gets its own permissions
			{
				Config: testAccResourceAPIClientAccessConfig(rName, false, `
  user_delegated_permissions = ["orders:read"]
  client_permissions         = ["orders:read", "orders:write"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(resourceName, "api_id", "pocketid_api.test", "id"),
					resource.TestCheckResourceAttrPair(resourceName, "client_id", "pocketid_client.test", "id"),
					resource.TestCheckResourceAttr(resourceName, "user_delegated_permissions.#", "1"),
					resource.TestCheckTypeSetElemAttr(resourceName, "user_delegated_permissions.*", "orders:read"),
					resource.TestCheckResourceAttr(resourceName, "client_permissions.#", "2"),
					func(s *terraform.State) error {
						attributes := s.RootModule().Resources[resourceName].Primary.Attributes
						grantPath = "/api/admin/apis/" + attributes["api_id"] + "/clients/" + attributes["client_id"]
						return nil
					},
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "client_id",
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					attributes := s.RootModule().Resources[resourceName].Primary.Attributes
					return attributes["api_id"] + "/" + attributes["client_id"], nil
				},
			},
			// An empty set keeps the access without permissions, while an unset one revokes it
			{
				Config: testAccResourceAPIClientAccessConfig(rName, false, `
  user_delegated_permissions = []
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "user_delegated_permissions.#", "0"),
					resource.TestCheckNoResourceAttr(resourceName, "client_permissions.#"),
				),
			},
			// Access revoked outside Terraform is granted again
			{
				PreConfig: func() {
					if err := apiRequest(http.MethodDelete, grantPath, nil, nil); err != nil {
						t.Fatalf("revoking the access: %v", err)
					}
				},
				Config: testAccResourceAPIClientAccessConfig(rName, false, `
  client_permissions = ["orders:write"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "user_delegated_permissions.#"),
					resource.TestCheckTypeSetElemAttr(resourceName, "client_permissions.*", "orders:write"),
				),
			},
		},
	})
}

// TestAccResourceAPIClientAccess_rejected checks the access a client can't hold
func TestAccResourceAPIClientAccess_rejected(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceAPIClientAccessConfig(rName, false, `
  client_permissions = ["orders:delete"]
`),
				ExpectError: regexp.MustCompile(`has no permission "orders:delete"`),
			},
			// A public client can't act for itself, and Pocket ID grants nothing of what was asked for
			{
				Config: testAccResourceAPIClientAccessConfig(rName, true, `
  user_delegated_permissions = ["orders:read"]
  client_permissions         = ["orders:read"]
`),
				ExpectError: regexp.MustCompile(`granted\s+to\s+a\s+public\s+client`),
			},
			{
				Config: testAccResourceAPIClientAccessConfig(rName, true, `
  user_delegated_permissions = ["orders:read"]
`),
				Check: resource.TestCheckResourceAttr("pocketid_api_client_access.test", "user_delegated_permissions.#", "1"),
			},
		},
	})
}

// TestAccResourceAPIClientAccess_pocketIDAPI checks the access to the API of Pocket ID itself
func TestAccResourceAPIClientAccess_pocketIDAPI(t *testing.T) {
	resourceName := "pocketid_api_client_access.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")

	config := func(clientPermissions string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
}

resource "pocketid_api_client_access" "test" {
  api_id             = "00000000-0000-0000-0000-000000000000"
  client_id          = pocketid_client.test.id
  client_permissions = %[2]s
}
`, rName, clientPermissions)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`["users:read"]`),
				Check:  resource.TestCheckTypeSetElemAttr(resourceName, "client_permissions.*", "users:read"),
			},
			// A client that acts for itself has no account, so it can't hold the scopes that need one
			{
				Config:      config(`["users:read", "account:read"]`),
				ExpectError: regexp.MustCompile(`"account:read",\s+which\s+a\s+client\s+can.t\s+hold`),
			},
		},
	})
}

// TestAccResourceAPIClientAccess_clientIDWithSlash checks a client ID that doesn't fit into a path as it is
// The client is created through the API, as pocketid_client doesn't handle such an ID
func TestAccResourceAPIClientAccess_clientIDWithSlash(t *testing.T) {
	resourceName := "pocketid_api_client_access.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")
	clientID := rName + "/app"
	clientPath := "/api/admin/clients/~" + base64.RawURLEncoding.EncodeToString([]byte(clientID))

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			client := map[string]any{"id": clientID, "name": rName, "callbackURLs": []string{}}
			if err := apiRequest(http.MethodPost, "/api/admin/clients", client, nil); err != nil {
				t.Fatalf("creating the client: %v", err)
			}
			t.Cleanup(func() {
				if err := apiRequest(http.MethodDelete, clientPath, nil, nil); err != nil {
					t.Errorf("deleting the client: %v", err)
				}
			})
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_api" "test" {
  name     = %[1]q
  resource = "https://%[1]s.example.com"
}

resource "pocketid_api_client_access" "test" {
  api_id                     = pocketid_api.test.id
  client_id                  = %[2]q
  user_delegated_permissions = []
}
`, rName, clientID),
				Check: resource.TestCheckResourceAttr(resourceName, "client_id", clientID),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "client_id",
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[resourceName].Primary.Attributes["api_id"] + "/" + clientID, nil
				},
			},
		},
	})
}

func testAccResourceAPIClientAccessConfig(name string, public bool, access string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_api" "test" {
  name     = %[1]q
  resource = "https://%[1]s.example.com"

  permissions = {
    "orders:read"  = { name = "Read orders" }
    "orders:write" = { name = "Write orders" }
  }
}

resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  is_public     = %[2]t
}

resource "pocketid_api_client_access" "test" {
  api_id    = pocketid_api.test.id
  client_id = pocketid_client.test.id
%[3]s}
`, name, public, access)
}

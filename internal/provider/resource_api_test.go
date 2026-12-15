//go:build acc
// +build acc

package provider_test

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccResourceAPI_basic(t *testing.T) {
	resourceName := "pocketid_api.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")
	apiResource := "https://" + rName + ".example.com"

	var apiID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// An API starts without permissions and with the defaults
			{
				Config: testAccResourceAPIConfig(rName, apiResource, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "resource", apiResource),
					resource.TestCheckNoResourceAttr(resourceName, "access_token_signing_alg"),
					resource.TestCheckResourceAttr(resourceName, "allow_cimd_clients", "false"),
					resource.TestCheckNoResourceAttr(resourceName, "permissions.%"),
				),
			},
			// Every setting can be added to an existing API
			{
				Config: testAccResourceAPIConfig(rName+"-updated", apiResource, `
  access_token_signing_alg = "ES256"
  allow_cimd_clients       = true

  permissions = {
    "orders:read" = {
      name                     = "Read orders"
      description              = "See the orders"
      icon                     = "cart"
      allowed_for_cimd_clients = true
    }
    "orders:write" = {
      name = "Write orders"
    }
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName+"-updated"),
					resource.TestCheckResourceAttr(resourceName, "access_token_signing_alg", "ES256"),
					resource.TestCheckResourceAttr(resourceName, "allow_cimd_clients", "true"),
					resource.TestCheckResourceAttr(resourceName, "permissions.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.name", "Read orders"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.description", "See the orders"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.icon", "cart"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.allowed_for_cimd_clients", "true"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:write.name", "Write orders"),
					resource.TestCheckNoResourceAttr(resourceName, "permissions.orders:write.description"),
					resource.TestCheckNoResourceAttr(resourceName, "permissions.orders:write.icon"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:write.allowed_for_cimd_clients", "false"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// A permission that keeps its key is changed in place, while one that is left out is removed
			{
				Config: testAccResourceAPIConfig(rName, apiResource, `
  permissions = {
    "orders:read" = {
      name = "View orders"
    }
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "permissions.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.name", "View orders"),
					resource.TestCheckNoResourceAttr(resourceName, "permissions.orders:read.description"),
					resource.TestCheckNoResourceAttr(resourceName, "permissions.orders:read.icon"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.allowed_for_cimd_clients", "false"),
				),
			},
			// Removing a setting resets it, and a for expression may leave an empty permission map behind
			{
				Config: testAccResourceAPIConfig(rName, apiResource, `
  permissions = {}
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "access_token_signing_alg"),
					resource.TestCheckResourceAttr(resourceName, "allow_cimd_clients", "false"),
					resource.TestCheckResourceAttr(resourceName, "permissions.%", "0"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						apiID = v
						return nil
					}),
				),
			},
			// An API deleted outside Terraform is created again
			{
				PreConfig: func() {
					if err := apiRequest(http.MethodDelete, "/api/admin/apis/"+apiID, nil, nil); err != nil {
						t.Fatalf("deleting the API: %v", err)
					}
				},
				Config: testAccResourceAPIConfig(rName, apiResource, ""),
				Check: resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
					if v == apiID {
						return fmt.Errorf("the API still has the ID %s of the deleted one", v)
					}
					return nil
				}),
			},
		},
	})
}

// TestAccResourceAPI_createWithSettings checks the settings that Pocket ID only takes after the API exists
func TestAccResourceAPI_createWithSettings(t *testing.T) {
	resourceName := "pocketid_api.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceAPIConfig(rName, "https://"+rName+".example.com", `
  access_token_signing_alg = "ES256"
  allow_cimd_clients       = true

  permissions = {
    "orders:read" = {
      name                     = "Read orders"
      allowed_for_cimd_clients = true
    }
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "access_token_signing_alg", "ES256"),
					resource.TestCheckResourceAttr(resourceName, "allow_cimd_clients", "true"),
					resource.TestCheckResourceAttr(resourceName, "permissions.orders:read.allowed_for_cimd_clients", "true"),
				),
			},
		},
	})
}

// TestAccResourceAPI_failedCreate checks that an API whose settings Pocket ID rejects doesn't keep its resource taken
func TestAccResourceAPI_failedCreate(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	apiResource := "https://" + rName + ".example.com"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Pocket ID creates the API and only then rejects the permission, whose key is a scope of its own
			{
				Config: testAccResourceAPIConfig(rName, apiResource, `
  permissions = {
    "openid" = { name = "OpenID" }
  }
`),
				ExpectError: regexp.MustCompile(`reserved by Pocket ID`),
			},
			{
				Config: testAccResourceAPIConfig(rName, apiResource, `
  permissions = {
    "orders:read" = { name = "Read orders" }
  }
`),
				Check: resource.TestCheckResourceAttr("pocketid_api.test", "permissions.%", "1"),
			},
		},
	})
}

func testAccResourceAPIConfig(name, apiResource, settings string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_api" "test" {
  name     = %[1]q
  resource = %[2]q
%[3]s}
`, name, apiResource, settings)
}

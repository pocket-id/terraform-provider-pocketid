//go:build acc
// +build acc

package datasources_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccAPIDataSources(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	apiResource := "https://" + rName + ".example.com"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccAPIDataSourcesConfig(rName) + `
data "pocketid_api" "by_id" {
  id = pocketid_api.full.id
}

data "pocketid_api" "by_resource" {
  resource = pocketid_api.minimal.resource
}

data "pocketid_apis" "all" {
  depends_on = [pocketid_api.full, pocketid_api.minimal]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "name", rName+"-full"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "resource", apiResource+"/full"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "access_token_signing_alg", "ES256"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "allow_cimd_clients", "true"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.%", "2"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.orders:read.name", "Read orders"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.orders:read.description", "See your orders"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.orders:read.icon", "cart"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.orders:read.allowed_for_cimd_clients", "true"),
					resource.TestCheckResourceAttr("data.pocketid_api.by_id", "permissions.orders:write.allowed_for_cimd_clients", "false"),
					resource.TestCheckResourceAttrSet("data.pocketid_api.by_id", "created_at"),

					// Settings that aren't set read as null, so they match a resource that leaves them out
					resource.TestCheckResourceAttrPair("data.pocketid_api.by_resource", "id", "pocketid_api.minimal", "id"),
					resource.TestCheckNoResourceAttr("data.pocketid_api.by_resource", "access_token_signing_alg"),
					resource.TestCheckNoResourceAttr("data.pocketid_api.by_id", "permissions.orders:write.description"),
					resource.TestCheckNoResourceAttr("data.pocketid_api.by_id", "permissions.orders:write.icon"),

					// The list starts with the API of Pocket ID itself
					resource.TestCheckResourceAttr("data.pocketid_apis.all", "apis.0.id", "00000000-0000-0000-0000-000000000000"),
					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_apis.all", "apis.*", map[string]string{
						"name":                         rName + "-full",
						"resource":                     apiResource + "/full",
						"permissions.orders:read.name": "Read orders",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_apis.all", "apis.*", map[string]string{
						"name":          rName + "-minimal",
						"permissions.%": "0",
					}),
				),
			},
			{
				Config: testAccAPIDataSourcesConfig(rName) + fmt.Sprintf(`
data "pocketid_api" "missing" {
  resource = %q
}
`, apiResource+"/missing"),
				ExpectError: regexp.MustCompile(`API not found`),
			},
		},
	})
}

func testAccAPIDataSourcesConfig(name string) string {
	return fmt.Sprintf(`
resource "pocketid_api" "full" {
  name                     = "%[1]s-full"
  resource                 = "https://%[1]s.example.com/full"
  access_token_signing_alg = "ES256"
  allow_cimd_clients       = true

  permissions = {
    "orders:read" = {
      name                     = "Read orders"
      description              = "See your orders"
      icon                     = "cart"
      allowed_for_cimd_clients = true
    }
    "orders:write" = { name = "Write orders" }
  }
}

resource "pocketid_api" "minimal" {
  name     = "%[1]s-minimal"
  resource = "https://%[1]s.example.com/minimal"
}
`, name)
}

//go:build acc
// +build acc

package datasources_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccClientDataSources(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccClientDataSourcesConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.pocketid_client.full", "id", "pocketid_client.full", "id"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "name", rName+"-full"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "callback_urls.0", "https://example.com/callback"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "logout_callback_urls.0", "https://example.com/logout"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "launch_url", "https://example.com"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "is_public", "true"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "pkce_enabled", "true"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "requires_reauthentication", "true"),
					resource.TestCheckResourceAttr("data.pocketid_client.full", "has_logo", "false"),
					resource.TestCheckTypeSetElemAttrPair("data.pocketid_client.full", "allowed_user_groups.*", "pocketid_group.test", "id"),

					// Settings that aren't set read as null, so they match a resource that leaves them out
					resource.TestCheckNoResourceAttr("data.pocketid_client.minimal", "logout_callback_urls"),
					resource.TestCheckNoResourceAttr("data.pocketid_client.minimal", "launch_url"),
					resource.TestCheckNoResourceAttr("data.pocketid_client.minimal", "allowed_user_groups"),

					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_clients.all", "clients.*", map[string]string{
						"name":                      rName + "-full",
						"launch_url":                "https://example.com",
						"is_public":                 "true",
						"requires_reauthentication": "true",
						"allowed_user_groups.#":     "1",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_clients.all", "clients.*", map[string]string{
						"name":      rName + "-minimal",
						"is_public": "false",
					}),
				),
			},
		},
	})
}

func testAccClientDataSourcesConfig(name string) string {
	return fmt.Sprintf(`
resource "pocketid_group" "test" {
  name          = %[1]q
  friendly_name = %[1]q
}

resource "pocketid_client" "full" {
  name                      = "%[1]s-full"
  callback_urls             = ["https://example.com/callback"]
  logout_callback_urls      = ["https://example.com/logout"]
  launch_url                = "https://example.com"
  is_public                 = true
  requires_reauthentication = true
  allowed_user_groups       = [pocketid_group.test.id]
}

resource "pocketid_client" "minimal" {
  name          = "%[1]s-minimal"
  callback_urls = ["https://example.com/callback"]
}

data "pocketid_client" "full" {
  id = pocketid_client.full.id
}

data "pocketid_client" "minimal" {
  id = pocketid_client.minimal.id
}

data "pocketid_clients" "all" {
  depends_on = [pocketid_client.full, pocketid_client.minimal]
}
`, name)
}

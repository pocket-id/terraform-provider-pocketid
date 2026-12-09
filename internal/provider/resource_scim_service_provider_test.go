//go:build acc
// +build acc

package provider_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccResourceScimServiceProvider_basic(t *testing.T) {
	resourceName := "pocketid_scim_service_provider.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")
	clientName := rName + "-client"
	endpoint := "https://scim.example.com/v2"
	token := "test-bearer-token"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccResourceScimServiceProviderConfig_basic(clientName, endpoint, token, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "endpoint", endpoint),
					resource.TestCheckResourceAttr(resourceName, "token", token),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "client_id"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
					resource.TestCheckResourceAttr(resourceName, "disabled", "false"),
					resource.TestCheckResourceAttr(resourceName, "skip_cert_verify", "false"),
					testAccCheckScimServiceProviderExists(resourceName),
				),
			},
			// ImportState testing using the OIDC client ID.
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				// Import is keyed on the OIDC client ID, not the SCIM config ID,
				// so the import ID must be the client_id attribute value.
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[resourceName]
					if !ok {
						return "", fmt.Errorf("Not found: %s", resourceName)
					}
					return rs.Primary.Attributes["client_id"], nil
				},
				// Pocket ID never returns the token
				// Pocket ID returns created_at with nanosecond precision on create but truncated to seconds on GET
				ImportStateVerifyIgnore: []string{"token", "created_at"},
			},
			// Pocket ID needs the token when the endpoint changes
			{
				Config: testAccResourceScimServiceProviderConfig_basic(clientName, endpoint+"/updated", token+"-2", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "endpoint", endpoint+"/updated"),
					resource.TestCheckResourceAttr(resourceName, "token", token+"-2"),
					resource.TestCheckResourceAttr(resourceName, "disabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "skip_cert_verify", "true"),
				),
			},
			// Removing the token from the configuration removes it from Pocket ID
			{
				Config: testAccResourceScimServiceProviderConfig_withoutToken(clientName, endpoint+"/updated"),
				Check:  resource.TestCheckNoResourceAttr(resourceName, "token"),
			},
		},
	})
}

func testAccCheckScimServiceProviderExists(resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("Not found: %s", resourceName)
		}

		if rs.Primary.ID == "" {
			return errors.New("No SCIM service provider ID is set")
		}

		return nil
	}
}

func testAccResourceScimServiceProviderConfig_basic(clientName, endpoint, token string, disabled bool) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
}

resource "pocketid_scim_service_provider" "test" {
  client_id        = pocketid_client.test.id
  endpoint         = %[2]q
  token            = %[3]q
  disabled         = %[4]t
  skip_cert_verify = %[4]t
}
`, clientName, endpoint, token, disabled)
}

func testAccResourceScimServiceProviderConfig_withoutToken(clientName, endpoint string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
}

resource "pocketid_scim_service_provider" "test" {
  client_id = pocketid_client.test.id
  endpoint  = %[2]q
}
`, clientName, endpoint)
}

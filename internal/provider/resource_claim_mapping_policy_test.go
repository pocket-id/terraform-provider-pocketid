//go:build acc
// +build acc

package provider_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const builtInClaimMappingPolicyID = "00000000-0000-0000-0000-000000000000"

func TestAccResourceClaimMappingPolicy_basic(t *testing.T) {
	resourceName := "pocketid_claim_mapping_policy.test"
	rName := acctest.RandomWithPrefix("tf-acc-test")

	var policyID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClaimMappingPolicyConfig("test", rName, `
  claim_mappings = {
    "roles" = {
      source_type  = "user_field"
      source_value = "client_groups"
      scopes       = ["groups", "profile"]
      access_token = true
    }
    "https://example.com/tenant" = {
      source_type  = "static"
      source_value = "example"
      scopes       = ["openid"]
      id_token     = true
      user_info    = true
    }
  }
`) + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name                    = %q
  callback_urls           = ["https://example.com/callback"]
  claim_mapping_policy_id = pocketid_claim_mapping_policy.test.id
}
`, rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "is_default", "false"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.source_type", "user_field"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.source_value", "client_groups"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.scopes.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.access_token", "true"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.id_token", "false"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.roles.user_info", "false"),
					resource.TestCheckResourceAttrPair("pocketid_client.test", "claim_mapping_policy_id", resourceName, "id"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// The claims are replaced as a whole, and a policy may release none
			{
				Config: testAccResourceClaimMappingPolicyConfig("test", rName+"-updated", "claim_mappings = {}"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName+"-updated"),
					resource.TestCheckResourceAttr(resourceName, "claim_mappings.%", "0"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						policyID = v
						return nil
					}),
				),
			},
			// A policy deleted outside Terraform is created again
			{
				PreConfig: func() {
					if err := apiRequest(http.MethodDelete, "/api/admin/claim-mapping-policies/"+policyID, nil, nil); err != nil {
						t.Fatalf("deleting the claim mapping policy: %v", err)
					}
				},
				Config: testAccResourceClaimMappingPolicyConfig("test", rName, "claim_mappings = {}"),
				Check: resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
					if v == policyID {
						return fmt.Errorf("the claim mapping policy still has the ID %s of the deleted one", v)
					}
					return nil
				}),
			},
		},
	})
}

// TestAccResourceClaimMappingPolicy_default checks that the default can move between two policies in one apply, whichever Terraform updates first
func TestAccResourceClaimMappingPolicy_default(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := func(firstDefault, secondDefault bool) string {
		return testAccResourceClaimMappingPolicyConfig("first", rName+"-first", fmt.Sprintf("claim_mappings = {}\n  is_default = %t", firstDefault)) +
			testAccResourceClaimMappingPolicyConfig("second", rName+"-second", fmt.Sprintf("claim_mappings = {}\n  is_default = %t", secondDefault))
	}
	// checkBuiltInDefault verifies in Pocket ID whether the default fell back to the built-in policy
	checkBuiltInDefault := func(want bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			var policy struct {
				IsDefault bool `json:"isDefault"`
			}
			if err := apiRequest(http.MethodGet, "/api/admin/claim-mapping-policies/"+builtInClaimMappingPolicyID, nil, &policy); err != nil {
				return err
			}
			if policy.IsDefault != want {
				return fmt.Errorf("the built-in policy being the default is %t, expected %t", policy.IsDefault, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkBuiltInDefault(true),
		Steps: []resource.TestStep{
			{Config: config(true, false), Check: checkBuiltInDefault(false)},
			{Config: config(false, true), Check: checkBuiltInDefault(false)},
			{Config: config(false, false), Check: checkBuiltInDefault(true)},
			{Config: config(true, false), Check: checkBuiltInDefault(false)},
		},
	})
}

func testAccResourceClaimMappingPolicyConfig(label, name, settings string) string {
	return fmt.Sprintf(`
resource "pocketid_claim_mapping_policy" %q {
  name = %q
  %s
}
`, label, name, settings)
}

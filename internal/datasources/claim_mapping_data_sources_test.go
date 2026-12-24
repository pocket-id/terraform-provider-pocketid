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

func TestAccClaimMappingDataSources(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := fmt.Sprintf(`
data "pocketid_claim_mapping_policy" "built_in" {
  id = "00000000-0000-0000-0000-000000000000"
}

resource "pocketid_custom_scope" "used" {
  key         = "%[1]s-used"
  name        = "Used"
  description = "Used by the policy"
  icon        = "cart"
}

resource "pocketid_custom_scope" "unused" {
  key         = "%[1]s-unused"
  name        = "Unused"
  description = "Used by no policy"
}

# The claims of the built-in policy can be extended
resource "pocketid_claim_mapping_policy" "test" {
  name = %[1]q

  claim_mappings = merge(data.pocketid_claim_mapping_policy.built_in.claim_mappings, {
    "tenant" = {
      source_type  = "static"
      source_value = "example"
      scopes       = [pocketid_custom_scope.used.key]
      access_token = true
    }
  })
}
`, rName)
	duplicate := `
resource "pocketid_claim_mapping_policy" "duplicate" {
  name           = pocketid_claim_mapping_policy.test.name
  claim_mappings = pocketid_claim_mapping_policy.test.claim_mappings
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config + `
data "pocketid_claim_mapping_policy" "by_name" {
  name = pocketid_claim_mapping_policy.test.name
}

data "pocketid_claim_mapping_policies" "all" {
  depends_on = [pocketid_claim_mapping_policy.test]
}

data "pocketid_custom_scopes" "all" {
  depends_on = [pocketid_claim_mapping_policy.test, pocketid_custom_scope.unused]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.built_in", "is_default", "true"),
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.built_in", "claim_mappings.email.source_value", "email"),

					resource.TestCheckResourceAttrPair("data.pocketid_claim_mapping_policy.by_name", "id", "pocketid_claim_mapping_policy.test", "id"),
					resource.TestCheckResourceAttrPair("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.%", "pocketid_claim_mapping_policy.test", "claim_mappings.%"),
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.tenant.source_type", "static"),
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.tenant.source_value", "example"),
					resource.TestCheckTypeSetElemAttr("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.tenant.scopes.*", rName+"-used"),
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.tenant.access_token", "true"),
					resource.TestCheckResourceAttr("data.pocketid_claim_mapping_policy.by_name", "claim_mappings.tenant.id_token", "false"),
					resource.TestCheckResourceAttrSet("data.pocketid_claim_mapping_policy.by_name", "created_at"),

					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_claim_mapping_policies.all", "claim_mapping_policies.*", map[string]string{
						"name":       rName,
						"is_default": "false",
					}),

					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_custom_scopes.all", "custom_scopes.*", map[string]string{
						"key":         rName + "-used",
						"name":        "Used",
						"description": "Used by the policy",
						"icon":        "cart",
						"policies.#":  "1",
						"policies.0":  rName,
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_custom_scopes.all", "custom_scopes.*", map[string]string{
						"key":        rName + "-unused",
						"policies.#": "0",
					}),
				),
			},
			// Pocket ID allows several policies with the same name, which a scope then lists once for each of them
			{
				Config: config + duplicate + `
data "pocketid_custom_scopes" "all" {
  depends_on = [pocketid_claim_mapping_policy.duplicate]
}
`,
				Check: resource.TestCheckTypeSetElemNestedAttrs("data.pocketid_custom_scopes.all", "custom_scopes.*", map[string]string{
					"key":        rName + "-used",
					"policies.#": "2",
				}),
			},
			// Picking one of several policies with the same name could release the wrong claims
			{
				Config: config + duplicate + `
data "pocketid_claim_mapping_policy" "by_name" {
  name       = pocketid_claim_mapping_policy.test.name
  depends_on = [pocketid_claim_mapping_policy.duplicate]
}
`,
				ExpectError: regexp.MustCompile(`found\s+2`),
			},
			// A client on the default policy has an empty policy ID, which must not read as a policy without claims
			{
				Config: fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %q
  callback_urls = ["https://example.com/callback"]
}

data "pocketid_claim_mapping_policy" "of_client" {
  id = pocketid_client.test.claim_mapping_policy_id
}
`, rName),
				ExpectError: regexp.MustCompile(`length must be at least 1`),
			},
		},
	})
}

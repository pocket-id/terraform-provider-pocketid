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

func TestAccResourceCustomScope_basic(t *testing.T) {
	resourceName := "pocketid_custom_scope.test"
	key := acctest.RandomWithPrefix("tf-acc-test")

	var scopeID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceCustomScopeConfig(key, "Kubernetes role", `icon = "shield-user"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "key", key),
					resource.TestCheckResourceAttr(resourceName, "name", "Kubernetes role"),
					resource.TestCheckResourceAttr(resourceName, "description", "Share your role"),
					resource.TestCheckResourceAttr(resourceName, "icon", "shield-user"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						scopeID = v
						return nil
					}),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateId:     key,
				ImportStateVerify: true,
			},
			// Everything but the key changes in place, and removing the icon resets it
			{
				Config: testAccResourceCustomScopeConfig(key, "Cluster role", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPtr(resourceName, "id", &scopeID),
					resource.TestCheckResourceAttr(resourceName, "name", "Cluster role"),
					resource.TestCheckNoResourceAttr(resourceName, "icon"),
				),
			},
			// A scope deleted outside Terraform is created again
			{
				PreConfig: func() {
					if err := apiRequest(http.MethodDelete, "/api/admin/custom-scopes/"+scopeID, nil, nil); err != nil {
						t.Fatalf("deleting the custom scope: %v", err)
					}
				},
				Config: testAccResourceCustomScopeConfig(key, "Cluster role", ""),
				Check: resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
					if v == scopeID {
						return fmt.Errorf("the custom scope still has the ID %s of the deleted one", v)
					}
					scopeID = v
					return nil
				}),
			},
			// A scope that was created with the same key outside Terraform isn't taken over
			{
				PreConfig: func() {
					if err := apiRequest(http.MethodDelete, "/api/admin/custom-scopes/"+scopeID, nil, nil); err != nil {
						t.Fatalf("deleting the custom scope: %v", err)
					}
					var foreign struct {
						ID string `json:"id"`
					}
					body := map[string]string{"key": key, "name": "Foreign", "description": "Created outside Terraform"}
					if err := apiRequest(http.MethodPost, "/api/admin/custom-scopes", body, &foreign); err != nil {
						t.Fatalf("creating the custom scope: %v", err)
					}
					t.Cleanup(func() {
						if err := apiRequest(http.MethodDelete, "/api/admin/custom-scopes/"+foreign.ID, nil, nil); err != nil {
							t.Errorf("deleting the custom scope created outside Terraform: %v", err)
						}
					})
				},
				Config:      testAccResourceCustomScopeConfig(key, "Cluster role", ""),
				ExpectError: regexp.MustCompile(`Key\s+is\s+already\s+in\s+use`),
			},
		},
	})
}

// TestAccResourceCustomScope_usedByPolicy checks that a scope a policy uses can be replaced and removed, although Pocket ID refuses to delete it before the policy is updated
func TestAccResourceCustomScope_usedByPolicy(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	scope := func(key string) string {
		return testAccResourceCustomScopeConfig(key, "Kubernetes role", `
  lifecycle {
    create_before_destroy = true
  }
`)
	}
	policy := func(scope string) string {
		return fmt.Sprintf(`
resource "pocketid_claim_mapping_policy" "test" {
  name = %q
  claim_mappings = {
    "k8s_role" = {
      source_type  = "custom_claim"
      source_value = "k8s_role"
      scopes       = [%s]
      id_token     = true
    }
  }
}
`, rName, scope)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: scope(rName) + policy("pocketid_custom_scope.test.key"),
				Check:  resource.TestCheckTypeSetElemAttr("pocketid_claim_mapping_policy.test", "claim_mappings.k8s_role.scopes.*", rName),
			},
			{
				Config: scope(rName+"-replaced") + policy("pocketid_custom_scope.test.key"),
				Check:  resource.TestCheckTypeSetElemAttr("pocketid_claim_mapping_policy.test", "claim_mappings.k8s_role.scopes.*", rName+"-replaced"),
			},
			{
				Config: testAccProviderConfig() + policy(`"profile"`),
				Check:  resource.TestCheckTypeSetElemAttr("pocketid_claim_mapping_policy.test", "claim_mappings.k8s_role.scopes.*", "profile"),
			},
		},
	})
}

func testAccResourceCustomScopeConfig(key, name, settings string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_custom_scope" "test" {
  key         = %q
  name        = %q
  description = "Share your role"
  %s
}
`, key, name, settings)
}

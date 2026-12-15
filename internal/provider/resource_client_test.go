//go:build acc
// +build acc

package provider_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccResourceClient_basic(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create and Read testing
			{
				Config: testAccResourceClientConfig_basic("test-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "test-client"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.0", "https://example.com/callback"),
					resource.TestCheckResourceAttr(resourceName, "is_public", "false"),
					resource.TestCheckResourceAttr(resourceName, "pkce_enabled", "true"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "client_secret"),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "false"),
				),
			},
			// ImportState testing
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret"}, // Secret can't be retrieved after creation
			},
			// Update and Read testing
			{
				Config: testAccResourceClientConfig_basic("updated-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "updated-client"),
				),
			},
		},
	})
}

func TestAccResourceClient_publicClient(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_public("public-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "public-client"),
					resource.TestCheckResourceAttr(resourceName, "is_public", "true"),
					resource.TestCheckResourceAttr(resourceName, "pkce_enabled", "true"),
					resource.TestCheckNoResourceAttr(resourceName, "client_secret"),
				),
			},
		},
	})
}

func TestAccResourceClient_multipleCallbackURLs(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_multipleCallbacks("multi-callback-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "multi-callback-client"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.#", "3"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.0", "https://example.com/callback1"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.1", "https://example.com/callback2"),
					resource.TestCheckResourceAttr(resourceName, "callback_urls.2", "https://example.com/callback3"),
				),
			},
		},
	})
}

func TestAccResourceClient_withLogoutCallbacks(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_withLogoutCallbacks("logout-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "logout-client"),
					resource.TestCheckResourceAttr(resourceName, "logout_callback_urls.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "logout_callback_urls.0", "https://example.com/logout1"),
					resource.TestCheckResourceAttr(resourceName, "logout_callback_urls.1", "https://example.com/logout2"),
				),
			},
		},
	})
}

func TestAccResourceClient_withAllowedGroups(t *testing.T) {
	resourceName := "pocketid_client.test"
	groupResourceName := "pocketid_group.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_withAllowedGroups(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "restricted-client"),
					resource.TestCheckResourceAttr(resourceName, "allowed_user_groups.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", groupResourceName, "id"),
				),
			},
		},
	})
}

func TestAccResourceClient_groupOrderingStable(t *testing.T) {
	resourceName := "pocketid_client.test"

	groupA, groupB, groupC := "pocketid_group.a.id", "pocketid_group.b.id", "pocketid_group.c.id"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_groupOrdering(groupA, groupB, groupC),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "allowed_user_groups.#", "3"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", "pocketid_group.a", "id"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", "pocketid_group.b", "id"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", "pocketid_group.c", "id"),
				),
			},
			{
				// Same three groups, reversed. Ordering is not a change.
				Config: testAccResourceClientConfig_groupOrdering(groupC, groupB, groupA),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			{
				// Dropping a group is a real change: set semantics must not mask it.
				Config: testAccResourceClientConfig_groupOrdering(groupA, groupB),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "allowed_user_groups.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", "pocketid_group.a", "id"),
					resource.TestCheckTypeSetElemAttrPair(resourceName, "allowed_user_groups.*", "pocketid_group.b", "id"),
				),
			},
		},
	})
}

func TestAccResourceClient_emptyAllowedGroups(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_emptyAllowedGroups(),
				Check: resource.TestCheckResourceAttr(
					resourceName, "allowed_user_groups.#", "0",
				),
			},
			{
				// An empty set must stay empty, not null.
				Config: testAccResourceClientConfig_emptyAllowedGroups(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestAccResourceClient_pkceDisabled(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_pkceDisabled("no-pkce-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "no-pkce-client"),
					resource.TestCheckResourceAttr(resourceName, "pkce_enabled", "false"),
				),
			},
		},
	})
}

func TestAccResourceClient_invalidCallbackURL(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccResourceClientConfig_invalidCallback(),
				ExpectError: regexp.MustCompile("invalid callback URL"),
			},
		},
	})
}

func TestAccResourceClient_emptyName(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccResourceClientConfig_emptyName(),
				ExpectError: regexp.MustCompile("Attribute name string length must be between 1 and 50"),
			},
		},
	})
}

// Test configuration functions

func testAccResourceClientConfig_basic(name, callbackURL string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = [%[2]q]
}
`, name, callbackURL)
}

func testAccResourceClientConfig_public(name string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  is_public     = true
}
`, name)
}

func testAccResourceClientConfig_multipleCallbacks(name string) string {
	return fmt.Sprintf(`
resource "pocketid_client" "test" {
  name = %[1]q
  callback_urls = [
    "https://example.com/callback1",
    "https://example.com/callback2",
    "https://example.com/callback3"
  ]
}
`, name)
}

func testAccResourceClientConfig_withLogoutCallbacks(name string) string {
	return fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  logout_callback_urls = [
    "https://example.com/logout1",
    "https://example.com/logout2"
  ]
}
`, name)
}

func testAccResourceClientConfig_withAllowedGroups() string {
	return `
resource "pocketid_group" "test" {
  name          = "test-group"
  friendly_name = "Test Group"
}

resource "pocketid_client" "test" {
  name          = "restricted-client"
  callback_urls = ["https://example.com/callback"]
  allowed_user_groups = [pocketid_group.test.id]
}
`
}

func testAccResourceClientConfig_groupOrdering(groupRefs ...string) string {
	return fmt.Sprintf(`
resource "pocketid_group" "a" {
  name          = "ordering-group-a"
  friendly_name = "Ordering Group A"
}

resource "pocketid_group" "b" {
  name          = "ordering-group-b"
  friendly_name = "Ordering Group B"
}

resource "pocketid_group" "c" {
  name          = "ordering-group-c"
  friendly_name = "Ordering Group C"
}

resource "pocketid_client" "test" {
  name          = "ordering-client"
  callback_urls = ["https://example.com/callback"]

  allowed_user_groups = [%[1]s]
}
`, strings.Join(groupRefs, ", "))
}

func testAccResourceClientConfig_emptyAllowedGroups() string {
	return `
resource "pocketid_client" "test" {
  name          = "empty-groups-client"
  callback_urls = ["https://example.com/callback"]

  allowed_user_groups = []
}
`
}

func testAccResourceClientConfig_pkceDisabled(name string) string {
	return fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  pkce_enabled  = false
}
`, name)
}

func testAccResourceClientConfig_invalidCallback() string {
	return `
resource "pocketid_client" "test" {
  name          = "invalid-client"
  callback_urls = ["not-a-valid-url"]
}
`
}

func testAccResourceClientConfig_emptyName() string {
	return `
resource "pocketid_client" "test" {
  name          = ""
  callback_urls = ["https://example.com/callback"]
}
`
}

func TestAccResourceClient_updateCallbackURLs(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with one callback URL
			{
				Config: testAccResourceClientConfig_basic("test-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "callback_urls.#", "1"),
				),
			},
			// Add more callback URLs
			{
				Config: testAccResourceClientConfig_multipleCallbacks("test-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "callback_urls.#", "3"),
				),
			},
			// Remove callback URLs
			{
				Config: testAccResourceClientConfig_basic("test-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "callback_urls.#", "1"),
				),
			},
		},
	})
}

func TestAccResourceClient_generateSecret(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create client and verify secret is set
			{
				Config: testAccResourceClientConfig_basic("test-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "client_secret"),
					testAccCheckClientSecretNotEmpty(resourceName),
				),
			},
		},
	})
}

func TestAccResourceClient_longName(t *testing.T) {
	longName := "This is a very long client name that might exceed typical length limits and tests the system's ability to handle long strings"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccResourceClientConfig_basic(longName, "https://example.com/callback"),
				ExpectError: regexp.MustCompile("Attribute name string length must be between 1 and 50"),
			},
		},
	})
}

func TestAccResourceClient_federatedIdentities(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_federatedIdentities("fed-client"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "fed-client"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.0.issuer", "https://issuer.example.com"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.0.subject", "subject-1"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.0.audience", "audience-1"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.0.replay_protection", "false"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.1.public_keys.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "federated_identities.1.replay_protection", "true"),
				),
			},
		},
	})
}

func testAccResourceClientConfig_federatedIdentities(name string) string {
	return fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]

  federated_identities = [
    {
      issuer   = "https://issuer.example.com"
      subject  = "subject-1"
      audience = "audience-1"
    },
    {
      issuer            = "https://keys.example.com"
      replay_protection = true
      # Pocket ID returns the properties of a key in another order, which must not show up as a change
      public_keys = [
        "{\"kty\":\"EC\",\"use\":\"sig\",\"crv\":\"P-256\",\"kid\":\"key-1\",\"x\":\"f83OJ3D2xF1Bg8vub9tLe1gHMzV76e8Tus9uPHvRVEU\",\"y\":\"x_FEzRu9m36HLN_tue659LNpXW6pCyStikYjKIWI5a0\"}",
      ]
    },
  ]
}
`, name)
}

// Test helper functions

func testAccCheckClientSecretNotEmpty(resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}

		secret := rs.Primary.Attributes["client_secret"]
		if secret == "" {
			return errors.New("client_secret is empty")
		}

		return nil
	}
}

func TestAccResourceClient_requiresPushedAuthorizationRequests(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Set PAR to true
			{
				Config: testAccResourceClientConfig_par("par-client", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "requires_pushed_authorization_requests", "true"),
				),
			},
			// Flip it back to false and confirm it applies cleanly.
			{
				Config: testAccResourceClientConfig_par("par-client", false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "requires_pushed_authorization_requests", "false"),
				),
			},
		},
	})
}

func TestAccResourceClient_customSecret(t *testing.T) {
	resourceName := "pocketid_client.test"
	customSecret := "custom-secret-0123456789abcdef"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with an explicit client_secret and verify it is honored
			// rather than overwritten by a generated value.
			{
				Config: testAccResourceClientConfig_withSecret("secret-client", customSecret),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", customSecret),
				),
			},
			// Re-applying the same config should not produce a diff.
			{
				Config:   testAccResourceClientConfig_withSecret("secret-client", customSecret),
				PlanOnly: true,
			},
		},
	})
}

func TestAccResourceClient_secretRotation(t *testing.T) {
	resourceName := "pocketid_client.test"
	initialSecret := "initial-secret-0123456789abcdef"
	rotatedSecret := "rotated-secret-abcdef0123456789"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_withSecret("rotate-client", initialSecret),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", initialSecret),
				),
			},
			// Changing client_secret must rotate it in place via an Update
			// call, not force replacement of the client.
			{
				Config: testAccResourceClientConfig_withSecret("rotate-client", rotatedSecret),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", rotatedSecret),
				),
			},
		},
	})
}

func TestAccResourceClient_secretPreservedWhenRemovedFromConfig(t *testing.T) {
	resourceName := "pocketid_client.test"
	customSecret := "preserved-secret-0123456789abcd"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Create with an explicit secret.
			{
				Config: testAccResourceClientConfig_withSecret("keep-secret-client", customSecret),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", customSecret),
				),
			},
			// Remove client_secret from the config entirely. Since it can't
			// be retrieved from the API after creation, the provider must
			// preserve the previously configured value rather than rotating
			// it or producing an inconsistent-result error.
			{
				Config: testAccResourceClientConfig_basic("keep-secret-client", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", customSecret),
				),
			},
			// Re-applying without client_secret should not keep producing a
			// diff (i.e. no perpetual drift/rotation attempts).
			{
				Config:   testAccResourceClientConfig_basic("keep-secret-client", "https://example.com/callback"),
				PlanOnly: true,
			},
		},
	})
}

func testAccResourceClientConfig_withSecret(name, secret string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  is_public     = false
  client_secret = %[2]q
}
`, name, secret)
}

func testAccResourceClientConfig_par(name string, par bool) string {
	// PAR applies to confidential clients; Pocket ID coerces it to false for
	// public clients, so this must use a non-public client.
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
  is_public     = false

  requires_pushed_authorization_requests = %[2]t
}
`, name, par)
}

func TestAccResourceClient_parPublicConflict(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// PAR on a public client is rejected at plan time.
				Config: testAccProviderConfig() + `
resource "pocketid_client" "test" {
  name          = "par-public-conflict"
  callback_urls = ["https://example.com/callback"]
  is_public     = true

  requires_pushed_authorization_requests = true
}
`,
				ExpectError: regexp.MustCompile("Invalid PAR configuration"),
			},
		},
	})
}

// TestAccResourceClient_preservesUnmanagedFields checks that updating a managed attribute does not reset settings the provider does not expose
func TestAccResourceClient_preservesUnmanagedFields(t *testing.T) {
	resourceName := "pocketid_client.test"

	var clientID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_basic("preserve-test", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
				),
			},
			{
				// Set the unmanaged fields out of band, the way an operator
				// would in the Pocket ID UI.
				PreConfig: func() {
					if err := setUnmanagedFields("/api/admin/clients/"+clientID, unmanagedClientFields); err != nil {
						t.Fatalf("seeding unmanaged fields: %v", err)
					}
				},
				// Change a managed attribute so the resource performs an Update.
				Config: testAccResourceClientConfig_basic("preserve-test-renamed", "https://example.com/callback"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "preserve-test-renamed"),
					func(*terraform.State) error {
						return checkUnmanagedFieldsPreserved("/api/admin/clients/"+clientID, unmanagedClientFields)
					},
				),
			},
		},
	})
}

// TestAccResourceClient_secretRotationRevokesPrevious checks that rotating client_secret revokes the secret it replaced
// The create-secret endpoint is additive, so without an explicit revoke the old secret stays usable indefinitely
func TestAccResourceClient_secretRotationRevokesPrevious(t *testing.T) {
	resourceName := "pocketid_client.test"
	initialSecret := "revoke-initial-0123456789abcdef"
	rotatedSecret := "revoke-rotated-abcdef0123456789"

	var clientID, firstSecretID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_withSecret("revoke-client", initialSecret),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "client_secret_id"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
					resource.TestCheckResourceAttrWith(resourceName, "client_secret_id", func(v string) error {
						firstSecretID = v
						return nil
					}),
					func(*terraform.State) error {
						return checkClientSecretCount(clientID, 1)
					},
				),
			},
			{
				Config: testAccResourceClientConfig_withSecret("revoke-client", rotatedSecret),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret", rotatedSecret),
					// The tracked id must have moved on from the first secret.
					resource.TestCheckResourceAttrWith(resourceName, "client_secret_id", func(v string) error {
						if v == firstSecretID {
							return errors.New("client_secret_id did not change after rotation")
						}
						return nil
					}),
					// And the superseded secret must be gone, not merely inactive.
					func(*terraform.State) error {
						if err := checkClientSecretCount(clientID, 1); err != nil {
							return err
						}
						return checkClientSecretAbsent(clientID, firstSecretID)
					},
				),
			},
		},
	})
}

// testAccResourceClientConfig_logoURLs renders a client with the given logo
// URLs; an empty URL leaves that attribute out of the configuration.
func testAccResourceClientConfig_logoURLs(name, logoURL, darkLogoURL string) string {
	var logos string
	if logoURL != "" {
		logos += fmt.Sprintf("  logo_url      = %q\n", logoURL)
	}
	if darkLogoURL != "" {
		logos += fmt.Sprintf("  dark_logo_url = %q\n", darkLogoURL)
	}
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
%[2]s}
`, name, logos)
}

// TestAccResourceClient_logoURL walks managed logos through their lifecycle:
// set on create, import, change, and removal.
func TestAccResourceClient_logoURL(t *testing.T) {
	resourceName := "pocketid_client.test"
	var clientID string
	var firstLogo []byte

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_logoURLs("logo-test", testLogoURL, testDarkLogoURL),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
					resource.TestCheckResourceAttr(resourceName, "logo_url", testLogoURL),
					resource.TestCheckResourceAttr(resourceName, "dark_logo_url", testDarkLogoURL),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "true"),
					resource.TestCheckResourceAttr(resourceName, "has_dark_logo", "true"),
					func(*terraform.State) error {
						if err := checkClientLogoFlags(clientID, true, true); err != nil {
							return err
						}
						var err error
						firstLogo, err = getClientLogo(clientID, true)
						return err
					},
				),
			},
			{
				// Pocket ID does not return logo URLs, so an import has none.
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret", "logo_url", "dark_logo_url"},
			},
			{
				Config: testAccResourceClientConfig_logoURLs("logo-test", testDarkLogoURL, testLogoURL),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "logo_url", testDarkLogoURL),
					resource.TestCheckResourceAttr(resourceName, "dark_logo_url", testLogoURL),
					func(*terraform.State) error {
						if err := checkClientLogoFlags(clientID, true, true); err != nil {
							return err
						}
						logo, err := getClientLogo(clientID, true)
						if err != nil {
							return err
						}
						if bytes.Equal(logo, firstLogo) {
							return errors.New("logo was not replaced after logo_url changed")
						}
						return nil
					},
				),
			},
			{
				Config: testAccResourceClientConfig_logoURLs("logo-test", testDarkLogoURL, testLogoURL),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: testAccResourceClientConfig_logoURLs("logo-test", testDarkLogoURL, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "dark_logo_url"),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "true"),
					resource.TestCheckResourceAttr(resourceName, "has_dark_logo", "false"),
					func(*terraform.State) error {
						return checkClientLogoFlags(clientID, true, false)
					},
				),
			},
			{
				Config: testAccResourceClientConfig_logoURLs("logo-test", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "logo_url"),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "false"),
					func(*terraform.State) error {
						return checkClientLogoFlags(clientID, false, false)
					},
				),
			},
		},
	})
}

// TestAccResourceClient_unmanagedLogoPreserved checks that a logo set outside
// Terraform survives an update of a client with no logo_url, and causes no
// diff.
func TestAccResourceClient_unmanagedLogoPreserved(t *testing.T) {
	resourceName := "pocketid_client.test"
	var clientID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_logoURLs("manual-logo", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "false"),
				),
			},
			{
				PreConfig: func() {
					if err := setClientLogoURL(clientID, testLogoURL); err != nil {
						t.Fatalf("setting logo: %v", err)
					}
				},
				Config: testAccResourceClientConfig_logoURLs("manual-logo-renamed", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "manual-logo-renamed"),
					resource.TestCheckResourceAttr(resourceName, "has_logo", "true"),
					func(*terraform.State) error {
						return checkClientLogoFlags(clientID, true, false)
					},
				),
			},
			{
				Config: testAccResourceClientConfig_logoURLs("manual-logo-renamed", "", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccResourceClient_logoDeletedOutOfBand checks that a managed logo
// deleted in the UI is set again on the next apply.
func TestAccResourceClient_logoDeletedOutOfBand(t *testing.T) {
	resourceName := "pocketid_client.test"
	var clientID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_logoURLs("drift-logo", testLogoURL, ""),
				Check: resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
					clientID = v
					return nil
				}),
			},
			{
				PreConfig: func() {
					c, err := testClient()
					if err != nil {
						t.Fatal(err)
					}
					if err := c.DeleteClientLogo(context.Background(), clientID, true); err != nil {
						t.Fatalf("deleting logo: %v", err)
					}
				},
				Config: testAccResourceClientConfig_logoURLs("drift-logo", testLogoURL, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "has_logo", "true"),
					func(*terraform.State) error {
						return checkClientLogoFlags(clientID, true, false)
					},
				),
			},
		},
	})
}

// TestAccResourceClient_logoURLRejected checks that a logo URL Pocket ID
// refuses fails the apply without leaving the new client behind.
func TestAccResourceClient_logoURLRejected(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccResourceClientConfig_logoURLs("rejected-logo", "http://127.0.0.1/logo.png", ""),
				ExpectError: regexp.MustCompile(`Error setting client logo`),
			},
			{
				PreConfig: func() {
					if err := checkNoClientNamed("rejected-logo"); err != nil {
						t.Fatal(err)
					}
				},
				Config:   testAccResourceClientConfig_basic("rejected-logo-check", "https://example.com/callback"),
				PlanOnly: true,
				// A new resource always has a pending create.
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// testAccResourceClientConfig_settings renders a client with the given optional settings, one attribute per line
func testAccResourceClientConfig_settings(name, settings string) string {
	return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %[1]q
  callback_urls = ["https://example.com/callback"]
%[2]s}
`, name, settings)
}

// TestAccResourceClient_settings walks the optional settings through their lifecycle: set on create, import, removal from the configuration, and change
func TestAccResourceClient_settings(t *testing.T) {
	resourceName := "pocketid_client.test"

	// The policy is created before the test case runs, which is what skips the test without TF_ACC
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance tests are skipped unless TF_ACC is set")
	}
	testAccPreCheck(t)

	// A client can only reference a claim mapping policy that exists
	var policy struct {
		ID string `json:"id"`
	}
	if err := apiRequest("POST", "/api/admin/claim-mapping-policies", map[string]any{"name": "settings-test-policy"}, &policy); err != nil {
		t.Fatalf("creating claim mapping policy: %v", err)
	}
	t.Cleanup(func() {
		if err := apiRequest("DELETE", "/api/admin/claim-mapping-policies/"+policy.ID, nil, nil); err != nil {
			t.Errorf("deleting claim mapping policy: %v", err)
		}
	})

	// Every setting differs from the value Pocket ID assigns, so a setting that was reset would be noticed
	initial := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(resourceName, "notes", "Set by Terraform"),
		resource.TestCheckResourceAttr(resourceName, "backchannel_logout_url", "https://example.com/backchannel-logout"),
		resource.TestCheckResourceAttr(resourceName, "skip_consent", "true"),
		resource.TestCheckResourceAttr(resourceName, "device_code_enabled", "false"),
		resource.TestCheckResourceAttr(resourceName, "token_signing_alg", "ES256"),
		resource.TestCheckResourceAttr(resourceName, "access_token_duration_minutes", "15"),
		resource.TestCheckResourceAttr(resourceName, "refresh_token_duration_minutes", "1440"),
		resource.TestCheckResourceAttr(resourceName, "claim_mapping_policy_id", policy.ID),
		resource.TestCheckResourceAttr(resourceName, "disabled", "true"),
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_settings("settings-client", fmt.Sprintf(`
  notes                          = "Set by Terraform"
  backchannel_logout_url         = "https://example.com/backchannel-logout"
  skip_consent                   = true
  device_code_enabled            = false
  token_signing_alg              = "ES256"
  access_token_duration_minutes  = 15
  refresh_token_duration_minutes = 1440
  claim_mapping_policy_id        = %q
  disabled                       = true
`, policy.ID)),
				Check: initial,
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret", "client_secret_id"},
			},
			// A setting that is removed from the configuration keeps its value, even when another attribute is updated
			{
				Config: testAccResourceClientConfig_settings("settings-client-renamed", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					initial,
					func(s *terraform.State) error {
						return checkUnmanagedFieldsPreserved("/api/admin/clients/"+s.RootModule().Resources[resourceName].Primary.ID, map[string]any{
							"notes":                "Set by Terraform",
							"skipConsent":          true,
							"deviceCodeEnabled":    false,
							"tokenSigningAlg":      "ES256",
							"claimMappingPolicyId": policy.ID,
							"disabled":             true,
						})
					},
				),
			},
			{
				Config: testAccResourceClientConfig_settings("settings-client-renamed", `
  notes                          = "Changed"
  backchannel_logout_url         = ""
  skip_consent                   = false
  device_code_enabled            = true
  token_signing_alg              = ""
  access_token_duration_minutes  = 30
  refresh_token_duration_minutes = 2880
  claim_mapping_policy_id        = ""
  disabled                       = false
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "notes", "Changed"),
					resource.TestCheckResourceAttr(resourceName, "backchannel_logout_url", ""),
					resource.TestCheckResourceAttr(resourceName, "skip_consent", "false"),
					resource.TestCheckResourceAttr(resourceName, "device_code_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "token_signing_alg", ""),
					resource.TestCheckResourceAttr(resourceName, "access_token_duration_minutes", "30"),
					resource.TestCheckResourceAttr(resourceName, "refresh_token_duration_minutes", "2880"),
					resource.TestCheckResourceAttr(resourceName, "claim_mapping_policy_id", ""),
					resource.TestCheckResourceAttr(resourceName, "disabled", "false"),
				),
			},
		},
	})
}

// TestAccResourceClient_defaultSettings checks that a client created without the optional settings reports the values Pocket ID assigns
func TestAccResourceClient_defaultSettings(t *testing.T) {
	resourceName := "pocketid_client.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_settings("default-settings-client", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "notes", ""),
					resource.TestCheckResourceAttr(resourceName, "skip_consent", "false"),
					resource.TestCheckResourceAttr(resourceName, "device_code_enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "access_token_duration_minutes", "60"),
					resource.TestCheckResourceAttr(resourceName, "disabled", "false"),
				),
			},
		},
	})
}

// TestAccResourceClient_secretExpiry checks that changing client_secret_expires_at replaces the secret, because the expiry of an existing secret can't be changed
func TestAccResourceClient_secretExpiry(t *testing.T) {
	resourceName := "pocketid_client.test"
	customSecret := "expiring-secret-0123456789abcdef"

	var clientID, secretID, secret string
	capture := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
			clientID = v
			return nil
		}),
		resource.TestCheckResourceAttrWith(resourceName, "client_secret_id", func(v string) error {
			secretID = v
			return nil
		}),
		resource.TestCheckResourceAttrWith(resourceName, "client_secret", func(v string) error {
			secret = v
			return nil
		}),
	)
	// checkReplaced verifies the tracked secret was replaced by one with the given expiry, and that the previous one was revoked
	checkReplaced := func(expiresAt string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			attrs := s.RootModule().Resources[resourceName].Primary.Attributes
			if attrs["client_secret_id"] == secretID {
				return errors.New("client_secret_id did not change")
			}
			if err := checkClientSecretAbsent(clientID, secretID); err != nil {
				return err
			}
			return checkClientSecretExpiry(clientID, attrs["client_secret_id"], expiresAt)
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_settings("expiry-client", `
  client_secret_expires_at = "2090-01-01T00:00:00Z"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					capture,
					func(*terraform.State) error {
						return checkClientSecretExpiry(clientID, secretID, "2090-01-01T00:00:00Z")
					},
				),
			},
			// An unrelated update keeps the secret
			{
				Config: testAccResourceClientConfig_settings("expiry-client-renamed", `
  client_secret_expires_at = "2090-01-01T00:00:00Z"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPtr(resourceName, "client_secret_id", &secretID),
					resource.TestCheckResourceAttrPtr(resourceName, "client_secret", &secret),
				),
			},
			// A secret that Pocket ID generated is replaced by a newly generated one
			{
				Config: testAccResourceClientConfig_settings("expiry-client-renamed", `
  client_secret_expires_at = "2091-01-01T00:00:00Z"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkReplaced("2091-01-01T00:00:00Z"),
					resource.TestCheckResourceAttrWith(resourceName, "client_secret", func(v string) error {
						if v == secret {
							return errors.New("client_secret did not change")
						}
						return nil
					}),
					capture,
				),
			},
			// A configured secret keeps its value across a new expiry
			{
				Config: testAccResourceClientConfig_settings("expiry-client-renamed", fmt.Sprintf(`
  client_secret            = %q
  client_secret_expires_at = "2091-01-01T00:00:00Z"
`, customSecret)),
				Check: capture,
			},
			{
				Config: testAccResourceClientConfig_settings("expiry-client-renamed", fmt.Sprintf(`
  client_secret            = %q
  client_secret_expires_at = "2092-01-01T00:00:00Z"
`, customSecret)),
				Check: resource.ComposeAggregateTestCheckFunc(
					checkReplaced("2092-01-01T00:00:00Z"),
					resource.TestCheckResourceAttr(resourceName, "client_secret", customSecret),
					capture,
				),
			},
			// Removing the expiry replaces the secret with one that never expires
			{
				Config: testAccResourceClientConfig_settings("expiry-client-renamed", fmt.Sprintf(`
  client_secret = %q
`, customSecret)),
				Check: checkReplaced(""),
			},
		},
	})
}

// TestAccResourceClient_publicToConfidential checks that a public client gets a secret when it becomes confidential
// Only creating a client used to generate one, which left such a client without any secret
func TestAccResourceClient_publicToConfidential(t *testing.T) {
	resourceName := "pocketid_client.test"

	var clientID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccResourceClientConfig_settings("public-to-confidential", `
  is_public = true
`),
				Check: resource.TestCheckNoResourceAttr(resourceName, "client_secret"),
			},
			{
				Config: testAccResourceClientConfig_settings("public-to-confidential", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "client_secret"),
					resource.TestCheckResourceAttrSet(resourceName, "client_secret_id"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
					func(*terraform.State) error {
						return checkClientSecretCount(clientID, 1)
					},
				),
			},
		},
	})
}

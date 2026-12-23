//go:build acc
// +build acc

package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// TestAccResourceClient_secretWriteOnly checks the client_secret_wo flow: the supplied secret is sent to Pocket ID,
// only client_secret_id lands in state, and client_secret_wo_version or the expiry are what replace the secret
func TestAccResourceClient_secretWriteOnly(t *testing.T) {
	resourceName := "pocketid_client.test"
	initialSecret := "wo-initial-0123456789abcdef"
	sameVersionSecret := "wo-ignored-0123456789abcdef"
	rotatedSecret := "wo-rotated-abcdef0123456789"
	secrets := []string{initialSecret, sameVersionSecret, rotatedSecret}

	var clientID, secretID string
	captureSecretID := resource.TestCheckResourceAttrWith(resourceName, "client_secret_id", func(v string) error {
		if v == "" {
			return errors.New("client_secret_id is empty")
		}
		secretID = v
		return nil
	})
	// replacedSecret checks the secret tracked before the step was revoked, and the client keeps a single secret
	replacedSecret := func() resource.TestCheckFunc {
		previous := ""
		return resource.ComposeAggregateTestCheckFunc(
			func(*terraform.State) error {
				previous = secretID
				return nil
			},
			captureSecretID,
			func(*terraform.State) error {
				if secretID == previous {
					return errors.New("client_secret_id did not change")
				}
				if err := checkClientSecretCount(clientID, 1); err != nil {
					return err
				}
				return checkClientSecretAbsent(clientID, previous)
			},
		)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Write-only attributes need Terraform 1.11 or later
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_11_0),
		},
		Steps: []resource.TestStep{
			{
				Config:            testAccResourceClientConfig_secretWO("wo-client", initialSecret, 1, ""),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "client_secret"),
					resource.TestCheckNoResourceAttr(resourceName, "client_secret_wo"),
					resource.TestCheckResourceAttr(resourceName, "client_secret_wo_version", "1"),
					resource.TestCheckResourceAttrWith(resourceName, "id", func(v string) error {
						clientID = v
						return nil
					}),
					captureSecretID,
					// Only the supplied secret may be valid, not the one Pocket ID created with the client
					func(*terraform.State) error {
						return checkClientSecretCount(clientID, 1)
					},
				),
			},
			{
				// A new value under the same version is not a replacement
				Config: testAccResourceClientConfig_secretWO("wo-client", sameVersionSecret, 1, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config:            testAccResourceClientConfig_secretWO("wo-client", rotatedSecret, 2, ""),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "client_secret_wo_version", "2"),
					resource.TestCheckNoResourceAttr(resourceName, "client_secret"),
					replacedSecret(),
				),
			},
			{
				// An expiry replaces the secret too, and must send the write-only value rather than let Pocket ID generate one
				Config:            testAccResourceClientConfig_secretWO("wo-client", rotatedSecret, 2, "2091-01-01T00:00:00Z"),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "client_secret"),
					replacedSecret(),
					func(*terraform.State) error {
						return checkClientSecretExpiry(clientID, secretID, "2091-01-01T00:00:00Z")
					},
				),
			},
			{
				// Neither write-only attribute is set by an import
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"client_secret", "client_secret_wo_version", "client_secret_expires_at"},
			},
		},
	})
}

// TestAccResourceClient_secretWriteOnlyConflicts checks the configuration rules around client_secret_wo
func TestAccResourceClient_secretWriteOnlyConflicts(t *testing.T) {
	cases := map[string]struct {
		attrs  string
		errMsg string
	}{
		"with client_secret": {
			attrs: `
  client_secret            = "conflict-0123456789abcdef"
  client_secret_wo         = "wo-conflict-0123456789abcdef"
  client_secret_wo_version = 1
`,
			errMsg: `cannot\s+be\s+specified\s+when`,
		},
		"public client": {
			attrs: `
  is_public                = true
  client_secret_wo         = "wo-conflict-0123456789abcdef"
  client_secret_wo_version = 1
`,
			errMsg: "can only be set for confidential clients",
		},
		"secret without version": {
			attrs: `
  client_secret_wo = "wo-conflict-0123456789abcdef"
`,
			errMsg: `must\s+be\s+specified\s+when`,
		},
		"version without secret": {
			attrs: `
  client_secret_wo_version = 1
`,
			errMsg: `must\s+be\s+specified\s+when`,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				TerraformVersionChecks: []tfversion.TerraformVersionCheck{
					tfversion.SkipBelow(tfversion.Version1_11_0),
				},
				Steps: []resource.TestStep{
					{
						Config:      testAccResourceClientConfig_settings("wo-conflict", tc.attrs),
						ExpectError: regexp.MustCompile(tc.errMsg),
					},
				},
			})
		})
	}
}

// stateExcludes fails when the serialized state contains any of the given values
func stateExcludes(values ...string) statecheck.StateCheck {
	return stateExcludesCheck{values: values}
}

type stateExcludesCheck struct{ values []string }

func (c stateExcludesCheck) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	raw, err := json.Marshal(req.State)
	if err != nil {
		resp.Error = err
		return
	}
	for _, v := range c.values {
		if bytes.Contains(raw, []byte(v)) {
			resp.Error = errors.New("state contains a client secret value")
			return
		}
	}
}

func testAccResourceClientConfig_secretWO(name, secret string, version int, expiresAt string) string {
	settings := fmt.Sprintf(`
  client_secret_wo         = %q
  client_secret_wo_version = %d
`, secret, version)
	if expiresAt != "" {
		settings += fmt.Sprintf("  client_secret_expires_at = %q\n", expiresAt)
	}
	return testAccResourceClientConfig_settings(name, settings)
}

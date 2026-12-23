//go:build acc
// +build acc

package provider_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/stretchr/testify/require"
)

// redactedPassword is what Pocket ID returns instead of a password that is set
const redactedPassword = "XXXXXXXXXX"

// writeOnlyVersionChecks skips a test on the Terraform versions without write-only attributes
var writeOnlyVersionChecks = []tfversion.TerraformVersionCheck{
	tfversion.SkipBelow(tfversion.Version1_11_0),
}

// TestAccResourceScimServiceProvider_tokenWriteOnly checks that token_wo reaches Pocket ID but not state, and is sent again when it's needed
func TestAccResourceScimServiceProvider_tokenWriteOnly(t *testing.T) {
	resourceName := "pocketid_scim_service_provider.test"
	clientName := acctest.RandomWithPrefix("tf-acc-test")
	endpoint := "https://scim.example.com/v2"
	secrets := []string{"plain-token-1", "wo-token-1", "wo-token-2"}
	config := func(endpoint, attrs string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "test" {
  name          = %q
  callback_urls = ["https://example.com/callback"]
}

resource "pocketid_scim_service_provider" "test" {
  client_id = pocketid_client.test.id
  endpoint  = %q
  %s
}
`, clientName, endpoint, attrs)
	}
	writeOnly := func(token string, version int) string {
		return fmt.Sprintf("token_wo = %q\n  token_wo_version = %d", token, version)
	}

	var clientID string
	hasToken := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			clientID = s.RootModule().Resources[resourceName].Primary.Attributes["client_id"]
			c, err := testClient()
			if err != nil {
				return err
			}
			provider, err := c.GetClientScimServiceProvider(context.Background(), clientID)
			if err != nil {
				return err
			}
			if provider.HasToken != want {
				return fmt.Errorf("expected hasToken to be %t", want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks:   writeOnlyVersionChecks,
		Steps: []resource.TestStep{
			{
				Config: config(endpoint, `token = "plain-token-1"`),
				Check:  hasToken(true),
			},
			{
				// Switching to the write-only token removes the plain one from state
				Config:            config(endpoint, writeOnly("wo-token-1", 1)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "token"),
					resource.TestCheckNoResourceAttr(resourceName, "token_wo"),
					resource.TestCheckResourceAttr(resourceName, "token_wo_version", "1"),
					hasToken(true),
				),
			},
			{
				// A new value under the same version doesn't show a diff
				Config: config(endpoint, writeOnly("wo-token-2", 1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Pocket ID rejects a new endpoint without the token, so this only works when it is sent under an unchanged version too
				Config:            config(endpoint+"/updated", writeOnly("wo-token-2", 1)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check:             hasToken(true),
			},
			{
				Config:            config(endpoint+"/updated", writeOnly("wo-token-2", 2)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check:             resource.TestCheckResourceAttr(resourceName, "token_wo_version", "2"),
			},
			{
				// A token removed outside Terraform is sent again
				PreConfig: func() {
					c, err := testClient()
					require.NoError(t, err)
					provider, err := c.GetClientScimServiceProvider(context.Background(), clientID)
					require.NoError(t, err)
					require.NoError(t, apiRequest("PATCH", "/api/admin/scim/service-provider/"+provider.ID, map[string]string{"token": ""}, nil))
				},
				Config: config(endpoint+"/updated", writeOnly("wo-token-2", 2)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				Check: hasToken(true),
			},
			{
				// Removing the write-only token removes it from Pocket ID
				Config: config(endpoint+"/updated", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "token_wo_version"),
					hasToken(false),
				),
			},
		},
	})
}

// TestAccResourceApplicationConfig_passwordsWriteOnly checks that the write-only passwords reach Pocket ID but not state, and are sent again when they're needed
func TestAccResourceApplicationConfig_passwordsWriteOnly(t *testing.T) {
	resourceName := "pocketid_application_config.test"
	secrets := []string{"smtp-plain-1", "ldap-plain-1", "smtp-wo-1", "ldap-wo-1", "smtp-wo-2", "ldap-wo-2"}
	config := func(server, attrs string) string {
		return testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_application_config" "test" {
  smtp_host = "smtp.%[1]s"
  smtp_port = "587"
  ldap_url  = "ldap://ldap.%[1]s"
  %[2]s
}
`, server, attrs)
	}
	writeOnly := func(value, version int) string {
		return fmt.Sprintf(`
  smtp_password_wo              = "smtp-wo-%[1]d"
  smtp_password_wo_version      = %[2]d
  ldap_bind_password_wo         = "ldap-wo-%[1]d"
  ldap_bind_password_wo_version = %[2]d
`, value, version)
	}

	// passwords checks what Pocket ID returns for both passwords, which is the placeholder or nothing
	passwords := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			c, err := testClient()
			if err != nil {
				return err
			}
			values, err := c.GetApplicationConfig(context.Background())
			if err != nil {
				return err
			}
			for _, key := range []string{"smtpPassword", "ldapBindPassword"} {
				if values[key] != want {
					return fmt.Errorf("expected %s to be %q", key, want)
				}
			}
			return nil
		}
	}
	placeholderInState := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(resourceName, "smtp_password", redactedPassword),
		resource.TestCheckResourceAttr(resourceName, "ldap_bind_password", redactedPassword),
		resource.TestCheckNoResourceAttr(resourceName, "smtp_password_wo"),
		resource.TestCheckNoResourceAttr(resourceName, "ldap_bind_password_wo"),
		passwords(redactedPassword),
	)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks:   writeOnlyVersionChecks,
		Steps: []resource.TestStep{
			{
				Config: config("example.com", `
  smtp_password      = "smtp-plain-1"
  ldap_bind_password = "ldap-plain-1"
`),
				Check: passwords(redactedPassword),
			},
			{
				// Switching to the write-only passwords removes the plain ones from state
				Config:            config("example.com", writeOnly(1, 1)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check:             placeholderInState,
			},
			{
				// A new value under the same version doesn't show a diff
				Config: config("example.com", writeOnly(2, 1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Pocket ID rejects a new server without its password, so this only works when it is sent under an unchanged version too
				Config:            config("example.org", writeOnly(2, 1)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check:             placeholderInState,
			},
			{
				Config:            config("example.org", writeOnly(2, 2)),
				ConfigStateChecks: []statecheck.StateCheck{stateExcludes(secrets...)},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "smtp_password_wo_version", "2"),
					resource.TestCheckResourceAttr(resourceName, "ldap_bind_password_wo_version", "2"),
					placeholderInState,
				),
			},
			{
				// Passwords cleared outside Terraform are sent again
				PreConfig: func() {
					c, err := testClient()
					require.NoError(t, err)
					_, err = c.UpdateApplicationConfig(context.Background(), map[string]string{"smtpPassword": "", "ldapBindPassword": ""})
					require.NoError(t, err)
				},
				Config: config("example.org", writeOnly(2, 2)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				Check: placeholderInState,
			},
			{
				// Removing the write-only passwords keeps them in Pocket ID
				Config: config("example.org", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "smtp_password_wo_version"),
					resource.TestCheckNoResourceAttr(resourceName, "ldap_bind_password_wo_version"),
					placeholderInState,
				),
			},
			{
				// An empty plain password clears it, which also leaves no password behind for the other tests
				Config: config("example.org", `
  smtp_password      = ""
  ldap_bind_password = ""
`),
				Check: passwords(""),
			},
		},
	})
}

// TestAccWriteOnly_configRules checks the rules around the write-only attributes of the SCIM service provider and the application configuration
func TestAccWriteOnly_configRules(t *testing.T) {
	resources := map[string]string{
		"token":              "resource \"pocketid_scim_service_provider\" \"test\" {\n  client_id = \"any\"\n  endpoint = \"https://scim.example.com\"\n",
		"smtp_password":      "resource \"pocketid_application_config\" \"test\" {\n",
		"ldap_bind_password": "resource \"pocketid_application_config\" \"test\" {\n",
	}
	cases := map[string]struct {
		attrs  string
		errMsg string
	}{
		"with the plain attribute": {"%[1]s = \"a\"\n %[1]s_wo = \"b\"\n %[1]s_wo_version = 1\n", `cannot\s+be\s+specified\s+when`},
		"without a version":        {"%[1]s_wo = \"b\"\n", `must\s+be\s+specified\s+when`},
		"version without a value":  {"%[1]s_wo_version = 1\n", `must\s+be\s+specified\s+when`},
		"empty":                    {"%[1]s_wo = \"\"\n %[1]s_wo_version = 1\n", `string\s+length\s+must\s+be\s+at\s+least\s+1`},
	}

	for secret, block := range resources {
		for name, tc := range cases {
			t.Run(secret+" "+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testAccPreCheck(t) },
					ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
					TerraformVersionChecks:   writeOnlyVersionChecks,
					Steps: []resource.TestStep{
						{
							Config:      testAccProviderConfig() + block + fmt.Sprintf(tc.attrs, secret) + "}\n",
							PlanOnly:    true,
							ExpectError: regexp.MustCompile(tc.errMsg),
						},
					},
				})
			})
		}
	}
}

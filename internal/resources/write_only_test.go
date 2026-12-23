package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWriteOnlyAttributes checks that every secret has a write-only value that can't reach state, and a version that does
func TestWriteOnlyAttributes(t *testing.T) {
	cases := map[string]struct {
		resource resource.Resource
		secrets  []string
	}{
		"client":                {NewClientResource(), []string{"client_secret"}},
		"SCIM service provider": {NewScimServiceProviderResource(), []string{"token"}},
		"application config":    {NewApplicationConfigResource(), []string{"smtp_password", "ldap_bind_password"}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := &resource.SchemaResponse{}
			tc.resource.Schema(context.Background(), resource.SchemaRequest{}, resp)
			// The framework rejects schemas such as a write-only attribute that is also computed
			require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

			for _, secret := range tc.secrets {
				wo, ok := resp.Schema.Attributes[secret+"_wo"]
				require.True(t, ok, secret)
				assert.True(t, wo.IsWriteOnly(), secret)
				assert.True(t, wo.IsSensitive(), secret)

				version, ok := resp.Schema.Attributes[secret+"_wo_version"]
				require.True(t, ok, secret)
				assert.False(t, version.IsWriteOnly(), secret)
			}
		})
	}
}

func TestScimServiceProviderRequestToken(t *testing.T) {
	cases := map[string]struct {
		token   types.String
		tokenWO types.String
		want    string
	}{
		"plain":      {types.StringValue("plain"), types.StringNull(), "plain"},
		"write-only": {types.StringNull(), types.StringValue("write-only"), "write-only"},
		// Pocket ID removes the token when it is empty
		"unset": {types.StringNull(), types.StringNull(), ""},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := scimServiceProviderRequest(&scimServiceProviderResourceModel{Token: tc.token}, tc.tokenWO)
			assert.Equal(t, tc.want, req.Token)
		})
	}
}

func TestApplicationConfigPatchPasswords(t *testing.T) {
	cases := map[string]struct {
		plan   applicationConfigModel
		config applicationConfigModel
		want   map[string]string
	}{
		"write-only values replace the planned placeholder": {
			plan: applicationConfigModel{
				SmtpPassword:     types.StringValue(redactedPassword),
				LdapBindPassword: types.StringValue(redactedPassword),
			},
			config: applicationConfigModel{
				SmtpPasswordWO:     types.StringValue("smtp-wo"),
				LdapBindPasswordWO: types.StringValue("ldap-wo"),
			},
			want: map[string]string{"smtpPassword": "smtp-wo", "ldapBindPassword": "ldap-wo"},
		},
		"a write-only value leaves the other password alone": {
			plan: applicationConfigModel{
				SmtpPassword:     types.StringValue(redactedPassword),
				LdapBindPassword: types.StringValue("ldap-plain"),
			},
			config: applicationConfigModel{SmtpPasswordWO: types.StringValue("smtp-wo")},
			want:   map[string]string{"smtpPassword": "smtp-wo", "ldapBindPassword": "ldap-plain"},
		},
		"removed passwords are kept in Pocket ID": {
			plan: applicationConfigModel{
				SmtpPassword:     types.StringUnknown(),
				LdapBindPassword: types.StringUnknown(),
			},
			want: map[string]string{},
		},
		"an empty password clears it": {
			plan: applicationConfigModel{SmtpPassword: types.StringValue("")},
			want: map[string]string{"smtpPassword": ""},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, applicationConfigPatch(&tc.plan, &tc.config))
		})
	}
}

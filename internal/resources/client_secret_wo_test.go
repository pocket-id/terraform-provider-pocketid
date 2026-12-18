package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
)

func TestReplacesClientSecretWriteOnly(t *testing.T) {
	confidential := func(wo types.String, version types.Int64, expiresAt types.String) *clientResourceModel {
		return &clientResourceModel{
			IsPublic:              types.BoolValue(false),
			ClientSecret:          types.StringNull(),
			ClientSecretWO:        wo,
			ClientSecretWOVersion: version,
			ClientSecretExpiresAt: expiresAt,
		}
	}
	noExpiry := types.StringNull()
	// Write-only values are never in state
	state := confidential(types.StringNull(), types.Int64Value(1), noExpiry)

	cases := map[string]struct {
		config *clientResourceModel
		want   bool
	}{
		"same version, new value": {
			config: confidential(types.StringValue("another-secret-0123456789"), types.Int64Value(1), noExpiry),
			want:   false,
		},
		"version bumped": {
			config: confidential(types.StringValue("rotated-secret-0123456789"), types.Int64Value(2), noExpiry),
			want:   true,
		},
		"expiry changed": {
			config: confidential(types.StringValue("same-secret-0123456789ab"), types.Int64Value(1), types.StringValue("2091-01-01T00:00:00Z")),
			want:   true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, replacesClientSecret(tc.config, tc.config, state))
		})
	}
}

func TestConfiguredClientSecret(t *testing.T) {
	assert.Equal(t, "wo-secret-0123456789abcdef", configuredClientSecret(&clientResourceModel{
		ClientSecret:   types.StringNull(),
		ClientSecretWO: types.StringValue("wo-secret-0123456789abcdef"),
	}), "a replaced secret must keep the write-only value rather than let Pocket ID generate one")

	assert.Equal(t, "plain-secret-0123456789ab", configuredClientSecret(&clientResourceModel{
		ClientSecret:   types.StringValue("plain-secret-0123456789ab"),
		ClientSecretWO: types.StringNull(),
	}))

	assert.Equal(t, "", configuredClientSecret(&clientResourceModel{
		ClientSecret:   types.StringNull(),
		ClientSecretWO: types.StringNull(),
	}))
}

func TestClientResourceSchemaWriteOnlySecret(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewClientResource().Schema(context.Background(), resource.SchemaRequest{}, resp)

	wo, ok := resp.Schema.Attributes["client_secret_wo"]
	assert.True(t, ok, "client_secret_wo attribute should exist")
	assert.True(t, wo.IsOptional(), "client_secret_wo should be optional")
	assert.False(t, wo.IsComputed(), "client_secret_wo should not be computed")
	assert.True(t, wo.IsSensitive(), "client_secret_wo should be sensitive")
	assert.True(t, wo.IsWriteOnly(), "client_secret_wo should be write-only")

	version, ok := resp.Schema.Attributes["client_secret_wo_version"]
	assert.True(t, ok, "client_secret_wo_version attribute should exist")
	assert.True(t, version.IsOptional(), "client_secret_wo_version should be optional")
	assert.False(t, version.IsWriteOnly(), "client_secret_wo_version must be stored in state")
}

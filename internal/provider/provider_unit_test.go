package provider_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pocketidprovider "github.com/pocket-id/terraform-provider-pocketid/internal/provider"
)

func TestProvider_Configure(t *testing.T) {
	tests := []struct {
		name      string
		baseURL   tftypes.Value
		apiToken  tftypes.Value
		env       map[string]string
		wantError string
	}{
		{
			name:     "environment fallback",
			baseURL:  tftypes.NewValue(tftypes.String, nil),
			apiToken: tftypes.NewValue(tftypes.String, nil),
			env:      map[string]string{"POCKETID_BASE_URL": "https://id.example.com", "POCKETID_API_TOKEN": "env-token"},
		},
		{
			name:      "missing base URL",
			baseURL:   tftypes.NewValue(tftypes.String, nil),
			apiToken:  tftypes.NewValue(tftypes.String, "token"),
			wantError: "Missing Pocket ID Base URL",
		},
		{
			name:      "missing API token",
			baseURL:   tftypes.NewValue(tftypes.String, "https://id.example.com"),
			apiToken:  tftypes.NewValue(tftypes.String, ""),
			wantError: "Missing Pocket ID API Token",
		},
		{
			name:      "unknown base URL",
			baseURL:   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			apiToken:  tftypes.NewValue(tftypes.String, "token"),
			wantError: "Unknown Pocket ID Base URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Start from an empty environment so only the case's variables apply
			t.Setenv("POCKETID_BASE_URL", "")
			t.Setenv("POCKETID_API_TOKEN", "")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			ctx := context.Background()
			p := pocketidprovider.New("test")()
			schemaResp := &provider.SchemaResponse{}
			p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			config := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
				"base_url":        tt.baseURL,
				"api_token":       tt.apiToken,
				"skip_tls_verify": tftypes.NewValue(tftypes.Bool, nil),
				"timeout":         tftypes.NewValue(tftypes.Number, nil),
			})
			resp := &provider.ConfigureResponse{}
			p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Raw: config, Schema: schemaResp.Schema}}, resp)

			if tt.wantError == "" {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.NotNil(t, resp.ResourceData)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

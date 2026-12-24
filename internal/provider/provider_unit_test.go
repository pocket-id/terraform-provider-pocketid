package provider_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
	pocketidprovider "github.com/pocket-id/terraform-provider-pocketid/internal/provider"
)

func TestProvider_Configure(t *testing.T) {
	tests := []struct {
		name      string
		baseURL   tftypes.Value
		apiToken  tftypes.Value
		clientID  string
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
			name:      "missing credentials",
			baseURL:   tftypes.NewValue(tftypes.String, "https://id.example.com"),
			apiToken:  tftypes.NewValue(tftypes.String, ""),
			wantError: "Missing Pocket ID Credentials",
		},
		{
			name:      "unknown base URL",
			baseURL:   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			apiToken:  tftypes.NewValue(tftypes.String, "token"),
			wantError: "Unknown Pocket ID Base URL",
		},
		{
			name:     "API token wins over client ID in environment",
			baseURL:  tftypes.NewValue(tftypes.String, "https://id.example.com"),
			apiToken: tftypes.NewValue(tftypes.String, nil),
			env:      map[string]string{"POCKETID_API_TOKEN": "env-token", "POCKETID_CLIENT_ID": "env-client"},
		},
		// Without an assertion the federated client fails, which shows that the API token from the environment isn't used
		{
			name:      "configured client ID wins over API token in environment",
			baseURL:   tftypes.NewValue(tftypes.String, "https://id.example.com"),
			apiToken:  tftypes.NewValue(tftypes.String, nil),
			clientID:  "client",
			env:       map[string]string{"POCKETID_API_TOKEN": "env-token"},
			wantError: "Unable to Create Pocket ID Client",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Start from an empty environment so only the case's variables apply
			t.Setenv("POCKETID_BASE_URL", "")
			t.Setenv("POCKETID_API_TOKEN", "")
			t.Setenv("POCKETID_CLIENT_ID", "")
			t.Setenv("POCKETID_CLIENT_ASSERTION", "")
			t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", "")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			ctx := context.Background()
			p := pocketidprovider.New("test")()
			schemaResp := &provider.SchemaResponse{}
			p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			clientID := tftypes.NewValue(tftypes.String, nil)
			if tt.clientID != "" {
				clientID = tftypes.NewValue(tftypes.String, tt.clientID)
			}
			config := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
				"base_url":         tt.baseURL,
				"api_token":        tt.apiToken,
				"client_id":        clientID,
				"client_assertion": tftypes.NewValue(tftypes.String, nil),
				"skip_tls_verify":  tftypes.NewValue(tftypes.Bool, nil),
				"timeout":          tftypes.NewValue(tftypes.Number, nil),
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

func TestProvider_Configure_BaseURLWithTrailingSlash(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/admin/users/user-id", r.URL.Path)
		_, _ = w.Write([]byte(`{"id":"user-id"}`))
	}))
	defer server.Close()

	ctx := t.Context()
	p := pocketidprovider.New("test")()
	schemaResp := &provider.SchemaResponse{}
	p.Schema(ctx, provider.SchemaRequest{}, schemaResp)

	config := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
		"base_url":         tftypes.NewValue(tftypes.String, server.URL+"/"),
		"api_token":        tftypes.NewValue(tftypes.String, "token"),
		"client_id":        tftypes.NewValue(tftypes.String, nil),
		"client_assertion": tftypes.NewValue(tftypes.String, nil),
		"skip_tls_verify":  tftypes.NewValue(tftypes.Bool, nil),
		"timeout":          tftypes.NewValue(tftypes.Number, nil),
	})
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Raw: config, Schema: schemaResp.Schema}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	_, err := resp.ResourceData.(*client.Client).GetUser(ctx, "user-id")
	require.NoError(t, err)
}

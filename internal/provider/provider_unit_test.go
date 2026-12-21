package provider_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
	pocketidprovider "github.com/pocket-id/terraform-provider-pocketid/internal/provider"
)

// serverURL stands for the URL of the test server in a case's base URL or environment
const serverURL = "{server}"

func TestProvider_Configure(t *testing.T) {
	null := tftypes.NewValue(tftypes.String, nil)
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

	tests := []struct {
		name        string
		baseURL     tftypes.Value
		apiToken    tftypes.Value
		accessToken tftypes.Value
		env         map[string]string
		wantError   string
		// wantHeader is the credential header the client sends, as "Name: value"
		wantHeader string
	}{
		{
			name:       "environment fallback",
			baseURL:    null,
			apiToken:   null,
			env:        map[string]string{"POCKETID_BASE_URL": serverURL, "POCKETID_API_TOKEN": "env-token"},
			wantHeader: "X-API-KEY: env-token",
		},
		{
			name:      "missing base URL",
			baseURL:   null,
			apiToken:  str("token"),
			wantError: "Missing Pocket ID Base URL",
		},
		{
			name:      "missing credentials",
			baseURL:   str("https://id.example.com"),
			apiToken:  str(""),
			wantError: "Missing Pocket ID Credentials",
		},
		{
			name:      "unknown base URL",
			baseURL:   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			apiToken:  str("token"),
			wantError: "Unknown Pocket ID Base URL",
		},
		{
			name:        "access token instead of API token",
			baseURL:     str(serverURL),
			apiToken:    null,
			accessToken: str("access-token"),
			wantHeader:  "Authorization: Bearer access-token",
		},
		{
			name:       "access token from environment",
			baseURL:    str(serverURL),
			apiToken:   null,
			env:        map[string]string{"POCKETID_ACCESS_TOKEN": "env-access-token"},
			wantHeader: "Authorization: Bearer env-access-token",
		},
		{
			name:       "API token in configuration wins over access token in environment",
			baseURL:    str(serverURL),
			apiToken:   str("token"),
			env:        map[string]string{"POCKETID_ACCESS_TOKEN": "env-access-token"},
			wantHeader: "X-API-KEY: token",
		},
		{
			name:        "access token in configuration wins over API token in environment",
			baseURL:     str(serverURL),
			apiToken:    null,
			accessToken: str("access-token"),
			env:         map[string]string{"POCKETID_API_TOKEN": "env-token"},
			wantHeader:  "Authorization: Bearer access-token",
		},
		{
			name:        "both credentials in configuration",
			baseURL:     str("https://id.example.com"),
			apiToken:    str("token"),
			accessToken: str("access-token"),
			wantError:   "Conflicting Pocket ID Credentials",
		},
		{
			name:      "both credentials in environment",
			baseURL:   str("https://id.example.com"),
			apiToken:  null,
			env:       map[string]string{"POCKETID_API_TOKEN": "env-token", "POCKETID_ACCESS_TOKEN": "env-access-token"},
			wantError: "Conflicting Pocket ID Credentials",
		},
		{
			name:        "unknown access token",
			baseURL:     str("https://id.example.com"),
			apiToken:    null,
			accessToken: tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			wantError:   "Unknown Pocket ID Access Token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Record the credential headers of the request the configured client sends
			var gotHeader string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if v := r.Header.Get("X-API-KEY"); v != "" {
					gotHeader = "X-API-KEY: " + v
				}
				if v := r.Header.Get("Authorization"); v != "" {
					gotHeader += "Authorization: " + v
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"test-client-id"}`))
			}))
			defer server.Close()
			withServer := func(v string) string { return strings.ReplaceAll(v, serverURL, server.URL) }

			// Start from an empty environment so only the case's variables apply
			t.Setenv("POCKETID_BASE_URL", "")
			t.Setenv("POCKETID_API_TOKEN", "")
			t.Setenv("POCKETID_ACCESS_TOKEN", "")
			for key, value := range tt.env {
				t.Setenv(key, withServer(value))
			}

			ctx := context.Background()
			p := pocketidprovider.New("test")()
			schemaResp := &provider.SchemaResponse{}
			p.Schema(ctx, provider.SchemaRequest{}, schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			// Fill in the test server and leave unset credentials null
			baseURL := tt.baseURL
			var raw string
			if baseURL.IsKnown() && !baseURL.IsNull() && baseURL.As(&raw) == nil {
				baseURL = tftypes.NewValue(tftypes.String, withServer(raw))
			}
			accessToken := tt.accessToken
			if accessToken.Type() == nil {
				accessToken = null
			}

			config := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
				"base_url":        baseURL,
				"api_token":       tt.apiToken,
				"access_token":    accessToken,
				"skip_tls_verify": tftypes.NewValue(tftypes.Bool, nil),
				"timeout":         tftypes.NewValue(tftypes.Number, nil),
			})
			resp := &provider.ConfigureResponse{}
			p.Configure(ctx, provider.ConfigureRequest{Config: tfsdk.Config{Raw: config, Schema: schemaResp.Schema}}, resp)

			if tt.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			// Send a request to check which credential the client authenticates with
			c, ok := resp.ResourceData.(*client.Client)
			require.True(t, ok)
			_, err := c.GetClient(ctx, "test-client-id")
			require.NoError(t, err)
			assert.Equal(t, tt.wantHeader, gotHeader)
		})
	}
}

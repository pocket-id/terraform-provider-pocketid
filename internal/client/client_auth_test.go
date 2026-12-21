package client_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

func TestClient_SendsCredentialHeader(t *testing.T) {
	tests := []struct {
		name          string
		newClient     func(url string) (*client.Client, error)
		wantAPIKey    string
		wantAuthorize string
	}{
		{
			name:       "API key",
			newClient:  func(url string) (*client.Client, error) { return client.NewClient(url, "test-key", false, 30) },
			wantAPIKey: "test-key",
		},
		{
			name: "access token",
			newClient: func(url string) (*client.Client, error) {
				return client.NewClientWithAccessToken(url, "test-access-token", false, 30)
			},
			wantAuthorize: "Bearer test-access-token",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, tt.wantAPIKey, r.Header.Get("X-API-KEY"))
				assert.Equal(t, tt.wantAuthorize, r.Header.Get("Authorization"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"test-client-id"}`))
			}))
			defer server.Close()

			c, err := tt.newClient(server.URL)
			require.NoError(t, err)

			_, err = c.GetClient(t.Context(), "test-client-id")
			require.NoError(t, err)
		})
	}
}

func TestNewClientWithAccessToken_RequiresToken(t *testing.T) {
	_, err := client.NewClientWithAccessToken("https://id.example.com", "", false, 30)
	require.Error(t, err)
}

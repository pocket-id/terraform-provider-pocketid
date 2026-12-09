package client_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

func TestGetApplicationConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/api/admin/application-configuration", r.URL.Path)
		assert.Equal(t, "test-token", r.Header.Get("X-API-KEY"))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]client.AppConfigVariable{
			{Key: "appName", Value: "My App"},
			{Key: "smtpPassword", Value: "XXXXXXXXXX"},
		})
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	cfg, err := c.GetApplicationConfig(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"appName": "My App", "smtpPassword": "XXXXXXXXXX"}, cfg)
}

func TestUpdateApplicationConfig(t *testing.T) {
	var receivedBody map[string]string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/api/admin/application-configuration", r.URL.Path)

		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.NoError(t, json.Unmarshal(body, &receivedBody))

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]client.AppConfigVariable{
			{Key: "appName", Value: "Updated App"},
			{Key: "smtpHost", Value: "smtp.example.com"},
		})
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	updated, err := c.UpdateApplicationConfig(t.Context(), map[string]string{"appName": "Updated App"})
	require.NoError(t, err)

	// Only the given keys are sent, so Pocket ID keeps the others
	assert.Equal(t, map[string]string{"appName": "Updated App"}, receivedBody)
	assert.Equal(t, map[string]string{"appName": "Updated App", "smtpHost": "smtp.example.com"}, updated)
}

func TestClient_UpdateApplicationImage(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\nnot-really-a-png")

	tests := []struct {
		image     client.ApplicationImage
		wantPath  string
		wantLight string
	}{
		{client.ApplicationImageLogo, "/api/admin/application-assets/logo", "true"},
		{client.ApplicationImageDarkLogo, "/api/admin/application-assets/logo", "false"},
		{client.ApplicationImageEmailLogo, "/api/admin/application-assets/email", ""},
		{client.ApplicationImageBackground, "/api/admin/application-assets/background", ""},
		{client.ApplicationImageFavicon, "/api/admin/application-assets/favicon", ""},
		{client.ApplicationImageDefaultProfilePicture, "/api/admin/application-assets/default-profile-picture", ""},
	}

	for _, tt := range tests {
		t.Run(string(tt.image), func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				assert.Equal(t, "PUT", r.Method)
				assert.Equal(t, tt.wantPath, r.URL.Path)
				assert.Equal(t, tt.wantLight, r.URL.Query().Get("light"))
				assert.Equal(t, "test-token", r.Header.Get("X-API-KEY"))

				filename, data := readUploadedFile(t, r)
				assert.Equal(t, "image.png", filename)
				assert.Equal(t, image, data)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			require.NoError(t, c.UpdateApplicationImage(t.Context(), tt.image, "image.png", image))
			assert.True(t, called)
		})
	}
}

func TestClient_DeleteApplicationImage(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		wantErr     bool
		errContains string
	}{
		{"reset", http.StatusNoContent, false, ""},
		// No custom image is set.
		{"not set", http.StatusNotFound, false, ""},
		{"server error", http.StatusInternalServerError, true, "HTTP 500"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "DELETE", r.Method)
				assert.Equal(t, "/api/admin/application-assets/logo", r.URL.Path)
				assert.Equal(t, "false", r.URL.Query().Get("light"))
				w.WriteHeader(tt.status)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			err = c.DeleteApplicationImage(t.Context(), client.ApplicationImageDarkLogo)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestClient_ApplicationImageSet(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		want    bool
		wantErr bool
	}{
		{"custom image set", http.StatusOK, true, false},
		{"no custom image", http.StatusNotFound, false, false},
		{"server error", http.StatusInternalServerError, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "GET", r.Method)
				assert.Equal(t, "/api/application-assets/logo", r.URL.Path)
				assert.Equal(t, "false", r.URL.Query().Get("light"))
				assert.Equal(t, "false", r.URL.Query().Get("default"))
				assert.NotEmpty(t, r.URL.Query().Get("skipCache"))
				w.WriteHeader(tt.status)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			got, err := c.ApplicationImageSet(t.Context(), client.ApplicationImageDarkLogo)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

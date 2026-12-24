package client_test

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

// A merge patch only clears a setting it names, so unset settings have to be sent as null
func TestClient_UpdateClient_SendsUnsetSettingsAsNull(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		for _, key := range []string{"launchURL", "logoutCallbackURLs"} {
			value, ok := body[key]
			assert.True(t, ok, "%s is missing from the patch", key)
			assert.Nil(t, value, key)
		}
		assert.Equal(t, map[string]any{"federatedIdentities": nil}, body["credentials"])
		assert.Equal(t, false, body["requiresReauthentication"])
		assert.NotContains(t, body, "logoUrl")

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"test-client-id"}`))
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	_, err = c.UpdateClient(t.Context(), "test-client-id", &client.OIDCClientCreateRequest{Name: "Client"})
	require.NoError(t, err)
}

func TestClient_ListUserGroups_FetchesAllPages(t *testing.T) {
	page := func(current, total, items int, groups ...client.UserGroup) *client.PaginatedResponse[client.UserGroup] {
		return &client.PaginatedResponse[client.UserGroup]{
			Data: groups,
			Pagination: client.PaginationInfo{
				TotalItems:   total,
				CurrentPage:  current,
				ItemsPerPage: items,
				TotalPages:   (total + items - 1) / items,
			},
		}
	}

	pages := map[string]*client.PaginatedResponse[client.UserGroup]{
		"": page(1, 5, 2,
			client.UserGroup{ID: "g1", Name: "group-1"},
			client.UserGroup{ID: "g2", Name: "group-2"},
		),
		"2": page(2, 5, 2,
			client.UserGroup{ID: "g3", Name: "group-3"},
			client.UserGroup{ID: "g4", Name: "group-4"},
		),
		"3": page(3, 5, 2,
			client.UserGroup{ID: "g5", Name: "group-5"},
		),
	}

	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
		assert.Equal(t, "/api/admin/user-groups", r.URL.Path)

		requested = append(requested, r.URL.RawQuery)
		response, ok := pages[r.URL.Query().Get("pagination[page]")]
		assert.True(t, ok, "unexpected page query %q", r.URL.RawQuery)
		if r.URL.Query().Get("pagination[page]") != "" {
			assert.Equal(t, "2", r.URL.Query().Get("pagination[limit]"))
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	result, err := c.ListUserGroups(t.Context())
	require.NoError(t, err)

	var ids []string
	for _, group := range result.Data {
		ids = append(ids, group.ID)
	}
	assert.Equal(t, []string{"g1", "g2", "g3", "g4", "g5"}, ids)
	assert.Equal(t, 3, result.Pagination.CurrentPage)
	assert.Equal(t, 5, result.Pagination.TotalItems)
	assert.Len(t, requested, 3)
}

func TestClient_ListUsers_StopsWhenPaginationIsIgnored(t *testing.T) {
	response := &client.PaginatedResponse[client.User]{
		Data: []client.User{
			{ID: "u1", Username: "user-1"},
			{ID: "u2", Username: "user-2"},
		},
		Pagination: client.PaginationInfo{
			TotalItems:   4,
			CurrentPage:  1,
			ItemsPerPage: 2,
			TotalPages:   2,
		},
	}

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "/api/admin/users", r.URL.Path)

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	result, err := c.ListUsers(t.Context())
	require.NoError(t, err)

	assert.Len(t, result.Data, 2)
	assert.Equal(t, 2, requests)
}

func TestClient_ErrorMessage(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"problem details", `{"title":"Bad Request","detail":"Invalid request"}`, "HTTP 400: Invalid request"},
		{"not problem details", `invalid json`, "HTTP 400: invalid json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = fmt.Fprint(w, tt.body)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			_, err = c.GetClient(t.Context(), "test-client-id")
			require.EqualError(t, err, tt.want)
		})
	}
}

func TestClient_RetryLogic(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			// Simulate transient errors for first 2 attempts
			w.WriteHeader(http.StatusServiceUnavailable)
			if _, err := fmt.Fprint(w, `{"detail": "Service temporarily unavailable"}`); err != nil {
				t.Fatalf("Failed to write response: %v", err)
			}
			return
		}
		// Success on third attempt
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(&client.OIDCClient{
			ID:   "test-client-id",
			Name: "Test Client",
		}); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)
	waits := client.RecordRetryWaits(t)

	result, err := c.GetClient(t.Context(), "test-client-id")
	require.NoError(t, err)
	assert.Equal(t, "test-client-id", result.ID)
	assert.Equal(t, 3, attempts)
	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second}, *waits, "backoff should double after each attempt")
}

func TestClient_RetryExhaustion(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		// Always return 503
		w.WriteHeader(http.StatusServiceUnavailable)
		if _, err := fmt.Fprint(w, `{"detail": "Service unavailable"}`); err != nil {
			t.Fatalf("Failed to write response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)
	waits := client.RecordRetryWaits(t)

	_, err = c.GetClient(t.Context(), "test-client-id")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "request failed after 4 attempts")
	assert.Equal(t, 4, attempts, "Should have made 4 attempts (initial + 3 retries)")
	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}, *waits)
}

func TestClient_NonRetryableError(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		// Return 404 which is not retryable
		w.WriteHeader(http.StatusNotFound)
		if _, err := fmt.Fprint(w, `{"detail": "Not found"}`); err != nil {
			t.Fatalf("Failed to write response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	_, err = c.GetClient(t.Context(), "test-client-id")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 404: Not found")
	assert.Equal(t, 1, attempts, "Should have made only 1 attempt (no retries for 404)")
}

// The error names the policy that uses the scope, whose name must not make the refused deletion look like the scope is already gone
func TestClient_DeleteCustomScope_RefusalNamingHTTP404(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"detail": "The scope is still used by the claim mapping policy 'HTTP 404'"}`)
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	require.Error(t, c.DeleteCustomScope(t.Context(), "test-scope-id"))
}

// readUploadedFile parses a multipart upload and returns the filename and
// contents of its "file" field.
func readUploadedFile(t *testing.T, r *http.Request) (string, []byte) {
	t.Helper()
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	require.NoError(t, err)
	require.Equal(t, "multipart/form-data", mediaType)

	file, header, err := r.FormFile("file")
	require.NoError(t, err)
	defer func() { _ = file.Close() }()

	data, err := io.ReadAll(file)
	require.NoError(t, err)
	return header.Filename, data
}

func TestClient_UpdateUserProfilePicture_RetryResendsBody(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\nnot-really-a-png")
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		_, data := readUploadedFile(t, r)
		assert.Equal(t, image, data, "attempt %d received a different body", attempts)
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	require.NoError(t, c.UpdateUserProfilePicture(t.Context(), "u1", "avatar.png", image))
	assert.Equal(t, 2, attempts)
}

func TestClient_UpdateUserCustomClaims_Clear(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "PUT", r.Method)
		assert.Equal(t, "/api/admin/custom-claims/user/test-user-id", r.URL.Path)

		// A nil slice must serialize as an empty array, not null.
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "[]", string(body))

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("[]"))
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	claims, err := c.UpdateUserCustomClaims(t.Context(), "test-user-id", nil)
	require.NoError(t, err)
	assert.Empty(t, claims)
}

func TestClient_RateLimitHandling(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			// Simulate rate limit for first 2 attempts
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			if _, err := fmt.Fprint(w, `{"detail": "Rate limit exceeded"}`); err != nil {
				t.Fatalf("Failed to write response: %v", err)
			}
			return
		}
		// Success on third attempt
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(&client.OIDCClient{
			ID:   "test-client-id",
			Name: "Test Client",
		}); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	waits := client.RecordRetryWaits(t)

	result, err := c.GetClient(t.Context(), "test-client-id")
	require.NoError(t, err)
	assert.Equal(t, "test-client-id", result.ID)
	assert.Equal(t, 3, attempts)
	assert.Equal(t, []time.Duration{time.Second, time.Second}, *waits, "Retry-After should replace the exponential backoff")
}

func TestClient_RateLimitWithoutRetryAfter(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 2 {
			// Simulate rate limit without Retry-After header
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			if _, err := fmt.Fprint(w, `{"detail": "Rate limit exceeded"}`); err != nil {
				t.Fatalf("Failed to write response: %v", err)
			}
			return
		}
		// Success on second attempt
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(&client.OIDCClient{
			ID:   "test-client-id",
			Name: "Test Client",
		}); err != nil {
			t.Fatalf("Failed to encode response: %v", err)
		}
	}))
	defer server.Close()

	c, err := client.NewClient(server.URL, "test-token", false, 30)
	require.NoError(t, err)

	waits := client.RecordRetryWaits(t)

	result, err := c.GetClient(t.Context(), "test-client-id")
	require.NoError(t, err)
	assert.Equal(t, "test-client-id", result.ID)
	assert.Equal(t, 2, attempts)
	assert.Equal(t, []time.Duration{time.Second}, *waits, "without Retry-After the exponential backoff applies")
}

func TestClient_DeleteClientSecret(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		wantErr     bool
		errContains string
	}{
		{"deleted", http.StatusNoContent, false, ""},
		// Already revoked elsewhere, for example in the Pocket ID UI.
		{"already gone", http.StatusNotFound, false, ""},
		{"server error", http.StatusInternalServerError, true, "HTTP 500"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "DELETE", r.Method)
				assert.Equal(t, "/api/admin/clients/c1/secrets/s1", r.URL.Path)
				w.WriteHeader(tt.status)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			err = c.DeleteClientSecret(t.Context(), "c1", "s1")
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestClient_DeleteClientLogo(t *testing.T) {
	tests := []struct {
		name        string
		light       bool
		status      int
		wantErr     bool
		errContains string
	}{
		{"light deleted", true, http.StatusNoContent, false, ""},
		{"dark deleted", false, http.StatusNoContent, false, ""},
		// Already removed elsewhere, for example in the Pocket ID UI.
		{"already gone", true, http.StatusNotFound, false, ""},
		{"server error", true, http.StatusInternalServerError, true, "HTTP 500"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "DELETE", r.Method)
				assert.Equal(t, "/api/admin/clients/c1/logo", r.URL.Path)
				assert.Equal(t, strconv.FormatBool(tt.light), r.URL.Query().Get("light"))
				w.WriteHeader(tt.status)
			}))
			defer server.Close()

			c, err := client.NewClient(server.URL, "test-token", false, 30)
			require.NoError(t, err)

			err = c.DeleteClientLogo(t.Context(), "c1", tt.light)
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errContains)
				return
			}
			assert.NoError(t, err)
		})
	}
}

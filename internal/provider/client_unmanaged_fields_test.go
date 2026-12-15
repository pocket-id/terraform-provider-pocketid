//go:build acc
// +build acc

package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"time"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

// unmanagedClientFields are client settings that the test configurations leave unset, set to values other than their defaults
var unmanagedClientFields = map[string]any{
	"notes":                       "set-outside-terraform",
	"skipConsent":                 true,
	"accessTokenDurationMinutes":  float64(120),
	"refreshTokenDurationMinutes": float64(4320),
}

func testClient() (*client.Client, error) {
	return client.NewClient(
		os.Getenv("POCKETID_BASE_URL"),
		os.Getenv("POCKETID_API_TOKEN"),
		false,
		30,
	)
}

// apiRequest sends a JSON request to the test instance and decodes the response into out unless it is nil
func apiRequest(method, path string, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, os.Getenv("POCKETID_BASE_URL")+path, bytes.NewReader(payload)) //nolint:gosec,noctx // The URL points at the test instance from POCKETID_BASE_URL
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", os.Getenv("POCKETID_API_TOKEN"))

	resp, err := http.DefaultClient.Do(req) //nolint:gosec // The URL points at the test instance from POCKETID_BASE_URL
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s %s: %s: %s", method, path, resp.Status, data)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// setUnmanagedFields sets, directly through the API, settings the configuration does not manage
func setUnmanagedFields(path string, fields map[string]any) error {
	return apiRequest(http.MethodPatch, path, fields, nil)
}

// checkUnmanagedFieldsPreserved verifies the values set by setUnmanagedFields survived a provider-driven update
func checkUnmanagedFieldsPreserved(path string, fields map[string]any) error {
	var got map[string]any
	if err := apiRequest(http.MethodGet, path, nil, &got); err != nil {
		return err
	}
	for key, want := range fields {
		if !reflect.DeepEqual(got[key], want) {
			return fmt.Errorf("%s was reset: got %v, want %v", key, got[key], want)
		}
	}
	return nil
}

// checkClientSecretCount asserts how many secrets the client currently has.
func checkClientSecretCount(clientID string, want int) error {
	c, err := testClient()
	if err != nil {
		return err
	}

	secrets, err := c.ListClientSecrets(context.Background(), clientID)
	if err != nil {
		return err
	}

	if len(secrets) != want {
		ids := make([]string, 0, len(secrets))
		for _, s := range secrets {
			ids = append(ids, s.ID)
		}
		return fmt.Errorf("expected %d client secret(s), got %d: %v", want, len(secrets), ids)
	}
	return nil
}

// checkClientSecretExpiry asserts when a specific secret expires, where an empty time means never
func checkClientSecretExpiry(clientID, secretID, want string) error {
	c, err := testClient()
	if err != nil {
		return err
	}

	secrets, err := c.ListClientSecrets(context.Background(), clientID)
	if err != nil {
		return err
	}

	for _, s := range secrets {
		if s.ID != secretID {
			continue
		}
		if s.ExpiresAt == nil {
			if want != "" {
				return fmt.Errorf("secret %s never expires, want %s", secretID, want)
			}
			return nil
		}
		got, err := time.Parse(time.RFC3339, *s.ExpiresAt)
		if err != nil {
			return err
		}
		wantTime, err := time.Parse(time.RFC3339, want)
		if err != nil || !got.Equal(wantTime) {
			return fmt.Errorf("secret %s expires at %s, want %q", secretID, got, want)
		}
		return nil
	}
	return fmt.Errorf("secret %s not found", secretID)
}

// checkClientSecretAbsent asserts a specific secret has been revoked.
func checkClientSecretAbsent(clientID, secretID string) error {
	c, err := testClient()
	if err != nil {
		return err
	}

	secrets, err := c.ListClientSecrets(context.Background(), clientID)
	if err != nil {
		return err
	}

	for _, s := range secrets {
		if s.ID == secretID {
			return fmt.Errorf("superseded secret %s is still present (active=%v)", secretID, s.IsActive)
		}
	}
	return nil
}

// Public images Pocket ID can download in acceptance tests. It refuses URLs
// that resolve to private addresses, so a local test server cannot be used.
const (
	testLogoURL     = "https://raw.githubusercontent.com/pocket-id/pocket-id/v2.16.0/backend/resources/default-images/logoLight.svg"
	testDarkLogoURL = "https://raw.githubusercontent.com/pocket-id/pocket-id/v2.16.0/backend/resources/default-images/logoDark.svg"
)

// setClientLogoURL sets a client's logo directly through the API, the way an
// operator would in the Pocket ID UI.
func setClientLogoURL(id, logoURL string) error {
	return apiRequest(http.MethodPatch, "/api/admin/clients/"+id, map[string]any{"logoUrl": logoURL}, nil)
}

// checkClientLogoFlags asserts which logos Pocket ID reports for a client.
func checkClientLogoFlags(id string, wantLogo, wantDarkLogo bool) error {
	c, err := testClient()
	if err != nil {
		return err
	}

	got, err := c.GetClient(context.Background(), id)
	if err != nil {
		return err
	}

	if got.HasLogo != wantLogo {
		return fmt.Errorf("hasLogo: got %v, want %v", got.HasLogo, wantLogo)
	}
	if got.HasDarkLogo != wantDarkLogo {
		return fmt.Errorf("hasDarkLogo: got %v, want %v", got.HasDarkLogo, wantDarkLogo)
	}
	return nil
}

// checkNoClientNamed asserts no OIDC client with the given name exists.
func checkNoClientNamed(name string) error {
	c, err := testClient()
	if err != nil {
		return err
	}

	clients, err := c.ListClients(context.Background())
	if err != nil {
		return err
	}

	for _, cl := range clients.Data {
		if cl.Name == name {
			return fmt.Errorf("client %q (%s) was left behind", name, cl.ID)
		}
	}
	return nil
}

// getClientLogo returns the logo image Pocket ID serves for a client.
func getClientLogo(id string, light bool) ([]byte, error) {
	url := fmt.Sprintf("%s/api/clients/%s/logo?light=%t", os.Getenv("POCKETID_BASE_URL"), id, light)
	resp, err := http.Get(url) //nolint:gosec,noctx // The URL points at the test instance from POCKETID_BASE_URL
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

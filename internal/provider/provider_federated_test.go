//go:build acc
// +build acc

package provider_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAccProvider_federatedCredential manages a group as a client that authenticates with the ID tokens of an Actions job
func TestAccProvider_federatedCredential(t *testing.T) {
	const issuer = "https://actions.example.com"
	const subject = "repo:example/infrastructure:ref:refs/heads/main"
	rName := acctest.RandomWithPrefix("tf-acc-test")

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	// Issue ID tokens like GitHub Actions and Forgejo Actions do
	var issued atomic.Int32
	actions := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer request-token", r.Header.Get("Authorization"))
		idToken, err := signJWT(key, map[string]any{
			"iss": issuer,
			"sub": subject,
			"aud": r.URL.Query().Get("audience"),
			"exp": time.Now().Add(time.Minute).Unix(),
			"jti": fmt.Sprintf("%s-%d", rName, issued.Add(1)),
		})
		assert.NoError(t, err)
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{"value": idToken}))
	}))
	defer actions.Close()
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_URL", actions.URL+"/?api-version=2.0")
	t.Setenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN", "request-token")

	setup := testAccProviderConfig() + fmt.Sprintf(`
resource "pocketid_client" "terraform" {
  client_id     = %[1]q
  name          = %[1]q
  callback_urls = []

  federated_identities = [{
    issuer  = %[2]q
    subject = %[3]q
    public_keys = [jsonencode({
      kty = "RSA"
      kid = "test"
      alg = "RS256"
      n   = %[4]q
      e   = "AQAB"
    })]
    replay_protection = true
  }]
}

resource "pocketid_api_client_access" "terraform" {
  api_id             = "00000000-0000-0000-0000-000000000000"
  client_id          = pocketid_client.terraform.id
  client_permissions = ["groups:read", "groups:write"]
}
`, rName, issuer, subject, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))

	resource.Test(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		// An alias would share the credentials of the default provider, because the test framework runs both in one server
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"pocketid":  testAccProtoV6ProviderFactories["pocketid"],
			"federated": testAccProtoV6ProviderFactories["pocketid"],
		},
		Steps: []resource.TestStep{
			{Config: setup},
			// Planning and applying each send an ID token, and replay protection rejects one that is sent twice
			{
				Config: setup + fmt.Sprintf(`
provider "federated" {
  client_id = %[1]q
}

resource "pocketid_group" "test" {
  provider      = federated
  name          = %[1]q
  friendly_name = %[1]q
  depends_on    = [pocketid_api_client_access.terraform]
}
`, rName),
				Check: func(*terraform.State) error {
					assert.Positive(t, issued.Load(), "the provider requested no ID token")
					return nil
				},
			},
		},
	})
}

func signJWT(key *rsa.PrivateKey, claims map[string]any) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	unsigned := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

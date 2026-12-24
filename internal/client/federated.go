package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// NewFederatedClient creates a new Pocket ID API client that acts as an OIDC client, authenticated by a token of the platform Terraform runs on
// An empty assertion is requested from GitHub Actions or Forgejo Actions
func NewFederatedClient(ctx context.Context, baseURL, clientID, assertion string, skipTLSVerify bool, timeout int64) (*Client, error) {
	// Keep the tokens in the responses below out of the trace log
	ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "body")

	// Terraform creates a new client to plan and another one to apply, so each requests its own assertion to pass the replay protection of Pocket ID
	if assertion == "" {
		var err error
		assertion, err = requestActionsIDToken(ctx, baseURL, timeout)
		if err != nil {
			return nil, err
		}
	}

	// Exchange the assertion for an access token to the API of Pocket ID, which holds every permission the client has as itself
	c := newClient(baseURL, skipTLSVerify, timeout)
	form := url.Values{
		"grant_type":            {"client_credentials"},
		"client_id":             {clientID},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
		"client_assertion":      {assertion},
		"resource":              {baseURL + "/api"},
	}
	body, err := c.doRawRequest(ctx, http.MethodPost, "/api/oidc/token", "application/x-www-form-urlencoded", []byte(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("error exchanging the client assertion for an access token: %w", err)
	}

	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &token); err != nil {
		return nil, fmt.Errorf("error unmarshaling the access token response: %w", err)
	}
	c.accessToken = token.AccessToken

	return c, nil
}

// requestActionsIDToken requests an ID token of the running job, which GitHub Actions and Forgejo Actions offer through the same variables
func requestActionsIDToken(ctx context.Context, audience string, timeout int64) (string, error) {
	requestURL := os.Getenv("ACTIONS_ID_TOKEN_REQUEST_URL")
	if requestURL == "" {
		return "", errors.New("no client assertion: set client_assertion or POCKETID_CLIENT_ASSERTION, " +
			"or let the job request ID tokens with the permission \"id-token: write\" in GitHub Actions or \"enable-openid-connect: true\" in Forgejo Actions")
	}

	// The URL already has a query, so the audience is appended to it
	c := newClient(requestURL, false, timeout)
	c.accessToken = os.Getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	body, err := c.doRequest(ctx, http.MethodGet, "&audience="+url.QueryEscape(audience), nil)
	if err != nil {
		return "", fmt.Errorf("error requesting an ID token of the job: %w", err)
	}

	var token struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(body, &token); err != nil {
		return "", fmt.Errorf("error unmarshaling the ID token response: %w", err)
	}

	return token.Value, nil
}

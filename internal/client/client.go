package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const contentTypeJSON = "application/json"

// Client represents a Pocket ID API client
type Client struct {
	baseURL     string
	apiToken    string
	accessToken string
	httpClient  *http.Client
}

// RateLimitError represents a 429 rate limit error with optional Retry-After information
type RateLimitError struct {
	StatusCode int
	Message    string
	RetryAfter string // Can be seconds or HTTP-date
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter != "" {
		return fmt.Sprintf("HTTP %d: %s (Retry-After: %s)", e.StatusCode, e.Message, e.RetryAfter)
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Message)
}

// NewClient creates a new Pocket ID API client that authenticates with an API key
func NewClient(baseURL, apiToken string, skipTLSVerify bool, timeout int64) (*Client, error) {
	if baseURL == "" {
		return nil, errors.New("base URL is required")
	}
	if apiToken == "" {
		return nil, errors.New("API token is required")
	}

	c := newClient(baseURL, skipTLSVerify, timeout)
	c.apiToken = apiToken
	return c, nil
}

func newClient(baseURL string, skipTLSVerify bool, timeout int64) *Client {
	// Configure HTTP client with TLS settings
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{
			// Allow users to skip TLS verification for development environments
			// This is controlled by provider configuration and defaults to false
			InsecureSkipVerify: skipTLSVerify, // #nosec G402 - Legitimate use case for development
		},
	}

	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout:   time.Duration(timeout) * time.Second,
			Transport: transport,
		},
	}
}

// doRequest performs an HTTP request to the Pocket ID API
func (c *Client) doRequest(ctx context.Context, method, endpoint string, body interface{}) ([]byte, error) {
	var jsonBody []byte
	if body != nil {
		var err error
		jsonBody, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("error marshaling request body: %w", err)
		}
	}
	return c.doRawRequest(ctx, method, endpoint, contentTypeJSON, jsonBody)
}

// waitBeforeRetry waits out the backoff unless the context ends first, and is a variable so tests can skip the wait
var waitBeforeRetry = func(ctx context.Context, backoff time.Duration) error {
	select {
	case <-time.After(backoff):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// doRawRequest performs an HTTP request with a pre-encoded body, retrying
// retryable failures.
func (c *Client) doRawRequest(ctx context.Context, method, endpoint, contentType string, body []byte) ([]byte, error) {
	const maxRetries = 3
	var lastErr error

	for attempt := 0; attempt <= maxRetries; attempt++ {
		var backoff time.Duration

		if attempt > 0 {
			// Exponential backoff: 1s, 2s, 4s
			backoff = time.Duration(1<<(attempt-1)) * time.Second

			// Special handling for rate limit errors to respect Retry-After header
			rateLimitErr := &RateLimitError{}
			if errors.As(lastErr, &rateLimitErr) && rateLimitErr.RetryAfter != "" {
				retryAfterSeconds := parseRetryAfter(rateLimitErr.RetryAfter)
				if retryAfterSeconds > 0 {
					backoff = time.Duration(retryAfterSeconds) * time.Second
					tflog.Info(ctx, "Rate limited, using Retry-After header", map[string]interface{}{
						"retry_after":     rateLimitErr.RetryAfter,
						"backoff_seconds": retryAfterSeconds,
					})
				}
			}

			tflog.Debug(ctx, "Retrying request after backoff", map[string]interface{}{
				"attempt": attempt,
				"backoff": backoff.String(),
			})

			if err := waitBeforeRetry(ctx, backoff); err != nil {
				return nil, fmt.Errorf("context cancelled during retry backoff: %w", err)
			}
		}

		respBody, err := c.doSingleRequest(ctx, method, endpoint, contentType, body)
		if err == nil {
			return respBody, nil
		}

		lastErr = err

		// Determine if error is retryable
		if !isRetryableError(err) {
			return nil, err
		}

		tflog.Warn(ctx, "Request failed with retryable error", map[string]interface{}{
			"error":        err.Error(),
			"attempt":      attempt + 1,
			"max_attempts": maxRetries + 1,
		})
	}

	return nil, fmt.Errorf("request failed after %d attempts: %w", maxRetries+1, lastErr)
}

// multipartFile encodes a single file as a multipart/form-data body and
// returns its content type and bytes.
func multipartFile(field, filename string, data []byte) (string, []byte, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile(field, filename)
	if err != nil {
		return "", nil, fmt.Errorf("error creating multipart body: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", nil, fmt.Errorf("error writing multipart body: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", nil, fmt.Errorf("error closing multipart body: %w", err)
	}
	return w.FormDataContentType(), buf.Bytes(), nil
}

// isRetryableError determines if an error is retryable
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}

	errStr := err.Error()

	// Network errors are retryable
	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "connection reset") ||
		strings.Contains(errStr, "no such host") ||
		strings.Contains(errStr, "timeout") {
		return true
	}

	// 5xx errors are retryable
	if strings.Contains(errStr, "HTTP 502") ||
		strings.Contains(errStr, "HTTP 503") ||
		strings.Contains(errStr, "HTTP 504") ||
		strings.Contains(errStr, "HTTP 500") {
		return true
	}

	// 429 Too Many Requests is retryable (rate limiting)
	if strings.Contains(errStr, "HTTP 429") {
		return true
	}

	// Check if it's a RateLimitError
	rateLimitError := &RateLimitError{}
	return errors.As(err, &rateLimitError)
}

// doSingleRequest performs a single HTTP request without retries
func (c *Client) doSingleRequest(ctx context.Context, method, endpoint, contentType string, body []byte) ([]byte, error) {
	var reqBody io.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}

	url := fmt.Sprintf("%s%s", c.baseURL, endpoint)
	req, err := http.NewRequestWithContext(ctx, method, url, reqBody) //nolint:gosec // The URL comes from the configuration or the CI platform Terraform runs on
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}

	// Set headers
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", contentTypeJSON)
	if c.apiToken != "" {
		req.Header.Set("X-API-KEY", c.apiToken)
	}
	if c.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.accessToken)
	}

	// Log request details (excluding sensitive headers)
	tflog.Debug(ctx, "Pocket ID API Request", map[string]interface{}{
		"method":   method,
		"url":      url,
		"endpoint": endpoint,
		"headers": map[string]string{
			"Content-Type": req.Header.Get("Content-Type"),
			"Accept":       req.Header.Get("Accept"),
		},
	})

	if body != nil {
		if contentType == contentTypeJSON {
			tflog.Debug(ctx, "Request Body", map[string]interface{}{
				"body": string(body),
			})
		} else {
			tflog.Debug(ctx, "Request Body", map[string]interface{}{
				"size_bytes": len(body),
			})
		}
	}

	resp, err := c.httpClient.Do(req) //nolint:gosec // The URL comes from the configuration or the CI platform Terraform runs on
	if err != nil {
		tflog.Error(ctx, "HTTP Request Failed", map[string]interface{}{
			"error": err.Error(),
			"url":   url,
		})
		return nil, fmt.Errorf("error making request: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			tflog.Warn(ctx, "Failed to close response body", map[string]interface{}{
				"error": err.Error(),
			})
		}
	}()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response body: %w", err)
	}

	// Log response details
	tflog.Debug(ctx, "Pocket ID API Response", map[string]interface{}{
		"status_code": resp.StatusCode,
		"status":      resp.Status,
		"url":         url,
	})

	tflog.Trace(ctx, "Response Body", map[string]interface{}{
		"body": string(respBody),
	})

	// Report the detail of a problem response, falling back to the raw body when there is none
	if resp.StatusCode >= 400 {
		message := string(respBody)
		var problem ProblemDetails
		if json.Unmarshal(respBody, &problem) == nil && problem.Detail != "" {
			message = problem.Detail
		}
		tflog.Error(ctx, "API Error", map[string]interface{}{
			"status_code": resp.StatusCode,
			"error":       message,
		})
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, &RateLimitError{
				StatusCode: resp.StatusCode,
				Message:    message,
				RetryAfter: resp.Header.Get("Retry-After"),
			}
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, message)
	}

	return respBody, nil
}

// IsNotFound reports whether a request failed because Pocket ID doesn't have what was asked for
func IsNotFound(err error) bool {
	return err != nil && strings.HasPrefix(err.Error(), "HTTP 404:")
}

// parseRetryAfter parses the Retry-After header value
// It can be either a delay in seconds or an HTTP-date
func parseRetryAfter(retryAfter string) int {
	// First try to parse as integer seconds
	if seconds, err := strconv.Atoi(retryAfter); err == nil && seconds > 0 {
		return seconds
	}

	// Try to parse as HTTP-date
	if t, err := http.ParseTime(retryAfter); err == nil {
		delay := time.Until(t).Seconds()
		if delay > 0 {
			return int(delay)
		}
	}

	// Default to 60 seconds if we can't parse
	return 60
}

// OIDC Client methods

// CreateClient creates a new OIDC client
func (c *Client) CreateClient(ctx context.Context, createReq *OIDCClientCreateRequest) (*OIDCClient, error) {
	body, err := c.doRequest(ctx, "POST", "/api/admin/clients", createReq)
	if err != nil {
		return nil, err
	}

	var result OIDCClient
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// GetClient retrieves an OIDC client by ID
func (c *Client) GetClient(ctx context.Context, clientID string) (*OIDCClient, error) {
	body, err := c.doRequest(ctx, "GET", "/api/admin/clients/"+clientID, nil)
	if err != nil {
		return nil, err
	}

	var result OIDCClient
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// UpdateClient updates an existing OIDC client
func (c *Client) UpdateClient(ctx context.Context, clientID string, updateReq *OIDCClientCreateRequest) (*OIDCClient, error) {
	body, err := c.doRequest(ctx, http.MethodPatch, "/api/admin/clients/"+clientID, updateReq)
	if err != nil {
		return nil, err
	}

	var result OIDCClient
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// DeleteClient deletes an OIDC client
func (c *Client) DeleteClient(ctx context.Context, clientID string) error {
	_, err := c.doRequest(ctx, "DELETE", "/api/admin/clients/"+clientID, nil)
	return err
}

// requestJSON performs a request to an endpoint that answers with a JSON object
func requestJSON[T any](ctx context.Context, c *Client, method, endpoint string, body any) (*T, error) {
	respBody, err := c.doRequest(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}

	var result T
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// listAllPages retrieves every page of a paginated list endpoint. The first
// request is sent without parameters, so servers that do not paginate the
// endpoint keep answering exactly as before.
func listAllPages[T any](ctx context.Context, c *Client, endpoint string) (*PaginatedResponse[T], error) {
	body, err := c.doRequest(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	var first PaginatedResponse[T]
	if err := json.Unmarshal(body, &first); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	if first.Pagination.TotalPages <= 1 || first.Pagination.CurrentPage >= first.Pagination.TotalPages {
		return &first, nil
	}

	result := first
	for page := first.Pagination.CurrentPage + 1; page <= first.Pagination.TotalPages; page++ {
		query := url.Values{}
		query.Set("pagination[page]", strconv.Itoa(page))
		if first.Pagination.ItemsPerPage > 0 {
			query.Set("pagination[limit]", strconv.Itoa(first.Pagination.ItemsPerPage))
		}

		body, err := c.doRequest(ctx, "GET", endpoint+"?"+query.Encode(), nil)
		if err != nil {
			return nil, err
		}

		var next PaginatedResponse[T]
		if err := json.Unmarshal(body, &next); err != nil {
			return nil, fmt.Errorf("error unmarshaling response: %w", err)
		}

		// A server that ignores the pagination parameters answers with the
		// first page again; stop rather than appending it as new entries.
		if next.Pagination.CurrentPage != page {
			break
		}

		result.Data = append(result.Data, next.Data...)
		result.Pagination = next.Pagination
	}

	return &result, nil
}

// ListClients retrieves all OIDC clients
func (c *Client) ListClients(ctx context.Context) (*PaginatedResponse[OIDCClient], error) {
	return listAllPages[OIDCClient](ctx, c, "/api/admin/clients")
}

// UpdateClientAllowedUserGroups updates the allowed user groups for an OIDC client
func (c *Client) UpdateClientAllowedUserGroups(ctx context.Context, clientID string, groupIDs []string) error {
	req := UpdateAllowedUserGroupsRequest{UserGroupIDs: groupIDs}
	_, err := c.doRequest(ctx, "PUT", fmt.Sprintf("/api/admin/clients/%s/allowed-user-groups", clientID), req)
	return err
}

// GenerateClientSecret adds a secret to an OIDC client.
// The secret is optional and a random secret is generated if it is left empty.
// The returned ID identifies the created secret so it can be revoked later.
func (c *Client) GenerateClientSecret(ctx context.Context, clientID string, secret string, expiresAt *string) (ClientSecretResponse, error) {
	req := ClientSecretRequest{Secret: secret, ExpiresAt: expiresAt}
	body, err := c.doRequest(ctx, "POST", fmt.Sprintf("/api/admin/clients/%s/secrets", clientID), req)
	if err != nil {
		return ClientSecretResponse{}, err
	}

	var result ClientSecretResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return ClientSecretResponse{}, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return result, nil
}

// DeleteClientSecret revokes a single secret of an OIDC client. A secret that
// is already gone is not an error: it may have been revoked in the Pocket ID
// UI.
func (c *Client) DeleteClientSecret(ctx context.Context, clientID, secretID string) error {
	_, err := c.doRequest(ctx, "DELETE", fmt.Sprintf("/api/admin/clients/%s/secrets/%s", clientID, secretID), nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// DeleteClientLogo removes the light (or, with light false, the dark) logo of
// an OIDC client. A logo that is already gone is not an error.
func (c *Client) DeleteClientLogo(ctx context.Context, clientID string, light bool) error {
	_, err := c.doRequest(ctx, http.MethodDelete, fmt.Sprintf("/api/admin/clients/%s/logo?light=%t", clientID, light), nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// ListClientSecrets returns the secrets of an OIDC client without their values.
func (c *Client) ListClientSecrets(ctx context.Context, clientID string) ([]ClientSecret, error) {
	body, err := c.doRequest(ctx, "GET", fmt.Sprintf("/api/admin/clients/%s/secrets", clientID), nil)
	if err != nil {
		return nil, err
	}

	var result []ClientSecret
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return result, nil
}

// User methods

// CreateUser creates a new user
func (c *Client) CreateUser(ctx context.Context, user *UserCreateRequest) (*User, error) {
	body, err := c.doRequest(ctx, "POST", "/api/admin/users", user)
	if err != nil {
		return nil, err
	}

	var result User
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// GetUser retrieves a user by ID
func (c *Client) GetUser(ctx context.Context, userID string) (*User, error) {
	body, err := c.doRequest(ctx, "GET", "/api/admin/users/"+userID, nil)
	if err != nil {
		return nil, err
	}

	var result User
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// UpdateUser updates an existing user
func (c *Client) UpdateUser(ctx context.Context, userID string, user *UserCreateRequest) (*User, error) {
	body, err := c.doRequest(ctx, http.MethodPatch, "/api/admin/users/"+userID, user)
	if err != nil {
		return nil, err
	}

	var result User
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// DeleteUser deletes a user
func (c *Client) DeleteUser(ctx context.Context, userID string) error {
	_, err := c.doRequest(ctx, "DELETE", "/api/admin/users/"+userID, nil)
	return err
}

// UpdateUserProfilePicture uploads a user's profile picture
func (c *Client) UpdateUserProfilePicture(ctx context.Context, userID, filename string, data []byte) error {
	contentType, body, err := multipartFile("file", filename, data)
	if err != nil {
		return err
	}
	_, err = c.doRawRequest(ctx, http.MethodPut, fmt.Sprintf("/api/admin/users/%s/profile-picture", userID), contentType, body)
	return err
}

// DeleteUserProfilePicture restores a user's default profile picture
func (c *Client) DeleteUserProfilePicture(ctx context.Context, userID string) error {
	_, err := c.doRequest(ctx, "DELETE", fmt.Sprintf("/api/admin/users/%s/profile-picture", userID), nil)
	return err
}

// ListUsers retrieves all users
func (c *Client) ListUsers(ctx context.Context) (*PaginatedResponse[User], error) {
	return listAllPages[User](ctx, c, "/api/admin/users")
}

// UpdateUserGroups updates the groups a user belongs to
func (c *Client) UpdateUserGroups(ctx context.Context, userID string, groupIDs []string) error {
	// Ensure groupIDs is never nil to serialize as empty array instead of null
	if groupIDs == nil {
		groupIDs = []string{}
	}
	req := UpdateUserGroupsRequest{UserGroupIDs: groupIDs}
	_, err := c.doRequest(ctx, "PUT", fmt.Sprintf("/api/admin/users/%s/user-groups", userID), req)
	return err
}

// UpdateUserCustomClaims replaces all custom claims for a user. The API
// performs a full replace: claims not present in the list are removed.
func (c *Client) UpdateUserCustomClaims(ctx context.Context, userID string, claims []CustomClaim) ([]CustomClaim, error) {
	if claims == nil {
		claims = []CustomClaim{}
	}
	body, err := c.doRequest(ctx, "PUT", "/api/admin/custom-claims/user/"+userID, claims)
	if err != nil {
		return nil, err
	}

	var result []CustomClaim
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return result, nil
}

// User Group methods

// CreateUserGroup creates a new user group
func (c *Client) CreateUserGroup(ctx context.Context, group *UserGroupCreateRequest) (*UserGroup, error) {
	body, err := c.doRequest(ctx, "POST", "/api/admin/user-groups", group)
	if err != nil {
		return nil, err
	}

	var result UserGroup
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// GetUserGroup retrieves a user group by ID
func (c *Client) GetUserGroup(ctx context.Context, groupID string) (*UserGroup, error) {
	body, err := c.doRequest(ctx, "GET", "/api/admin/user-groups/"+groupID, nil)
	if err != nil {
		return nil, err
	}

	var result UserGroup
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// UpdateUserGroup updates an existing user group
func (c *Client) UpdateUserGroup(ctx context.Context, groupID string, group *UserGroupCreateRequest) (*UserGroup, error) {
	body, err := c.doRequest(ctx, http.MethodPatch, "/api/admin/user-groups/"+groupID, group)
	if err != nil {
		return nil, err
	}

	var result UserGroup
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// DeleteUserGroup deletes a user group
func (c *Client) DeleteUserGroup(ctx context.Context, groupID string) error {
	_, err := c.doRequest(ctx, "DELETE", "/api/admin/user-groups/"+groupID, nil)
	return err
}

// ListUserGroups retrieves all user groups
func (c *Client) ListUserGroups(ctx context.Context) (*PaginatedResponse[UserGroup], error) {
	return listAllPages[UserGroup](ctx, c, "/api/admin/user-groups")
}

// UpdateGroupCustomClaims replaces all custom claims for a user group. The API
// performs a full replace: claims not present in the list are removed.
func (c *Client) UpdateGroupCustomClaims(ctx context.Context, groupID string, claims []CustomClaim) ([]CustomClaim, error) {
	if claims == nil {
		claims = []CustomClaim{}
	}
	body, err := c.doRequest(ctx, "PUT", "/api/admin/custom-claims/user-group/"+groupID, claims)
	if err != nil {
		return nil, err
	}

	var result []CustomClaim
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return result, nil
}

// OneTimeAccessToken represents a one-time access token. The create endpoint
// only returns the token value; pocket-id v2 exposes no GET endpoint.
type OneTimeAccessToken struct {
	Token string `json:"token"`
}

// OneTimeAccessTokenRequest represents a request to create a one-time access token.
// The API expects a ttl (lifetime) as a duration string, e.g. "15m" or "1h".
type OneTimeAccessTokenRequest struct {
	TTL string `json:"ttl"`
}

// Application configuration methods

// appConfigValues indexes the key/value variables the application configuration endpoints return by key
func appConfigValues(body []byte) (map[string]string, error) {
	var vars []AppConfigVariable
	if err := json.Unmarshal(body, &vars); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	values := make(map[string]string, len(vars))
	for _, v := range vars {
		values[v.Key] = v.Value
	}
	return values, nil
}

// GetApplicationConfig returns the application configuration by key, with the passwords that are set redacted
func (c *Client) GetApplicationConfig(ctx context.Context) (map[string]string, error) {
	body, err := c.doRequest(ctx, http.MethodGet, "/api/admin/application-configuration", nil)
	if err != nil {
		return nil, err
	}
	return appConfigValues(body)
}

// UpdateApplicationConfig updates the application configuration and returns the resulting configuration
func (c *Client) UpdateApplicationConfig(ctx context.Context, values map[string]string) (map[string]string, error) {
	body, err := c.doRequest(ctx, http.MethodPatch, "/api/admin/application-configuration", values)
	if err != nil {
		return nil, err
	}
	return appConfigValues(body)
}

// ApplicationImage identifies an application image by its endpoint under /api/admin/application-assets
type ApplicationImage string

const (
	ApplicationImageLogo                  ApplicationImage = "logo?light=true"
	ApplicationImageDarkLogo              ApplicationImage = "logo?light=false"
	ApplicationImageEmailLogo             ApplicationImage = "email"
	ApplicationImageBackground            ApplicationImage = "background"
	ApplicationImageFavicon               ApplicationImage = "favicon"
	ApplicationImageDefaultProfilePicture ApplicationImage = "default-profile-picture"
)

// ReadPath returns the endpoint that serves the image, which is public for every image but the default profile picture
func (image ApplicationImage) ReadPath() string {
	if image == ApplicationImageDefaultProfilePicture {
		return "/api/admin/application-assets/" + string(image)
	}
	return "/api/application-assets/" + string(image)
}

// UpdateApplicationImage uploads an application image
func (c *Client) UpdateApplicationImage(ctx context.Context, image ApplicationImage, filename string, data []byte) error {
	contentType, body, err := multipartFile("file", filename, data)
	if err != nil {
		return err
	}
	_, err = c.doRawRequest(ctx, http.MethodPut, "/api/admin/application-assets/"+string(image), contentType, body)
	return err
}

// ApplicationImageSet reports whether a custom version of an application image
// is set. The skipCache value is unique, so no cache in front of Pocket ID can
// answer for it.
func (c *Client) ApplicationImageSet(ctx context.Context, image ApplicationImage) (bool, error) {
	endpoint, err := url.Parse(image.ReadPath())
	if err != nil {
		return false, err
	}
	query := endpoint.Query()
	query.Set("default", "false")
	query.Set("skipCache", strconv.FormatInt(time.Now().UnixNano(), 10))
	endpoint.RawQuery = query.Encode()

	_, err = c.doRequest(ctx, http.MethodGet, endpoint.String(), nil)
	if IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// DeleteApplicationImage restores the default of an application image. An
// image that has no custom version is not an error.
func (c *Client) DeleteApplicationImage(ctx context.Context, image ApplicationImage) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/admin/application-assets/"+string(image), nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// CreateOneTimeAccessToken creates a new one-time access token for a user
func (c *Client) CreateOneTimeAccessToken(ctx context.Context, userID string, req *OneTimeAccessTokenRequest) (*OneTimeAccessToken, error) {
	tflog.Debug(ctx, "CreateOneTimeAccessToken request", map[string]interface{}{
		"user_id": userID,
		"ttl":     req.TTL,
	})

	body, err := c.doRequest(ctx, "POST", fmt.Sprintf("/api/admin/users/%s/one-time-access-token", userID), req)
	if err != nil {
		return nil, err
	}

	var token OneTimeAccessToken
	if err := json.Unmarshal(body, &token); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &token, nil
}

// SCIM service provider methods

// CreateScimServiceProvider creates a new SCIM service provider configuration.
func (c *Client) CreateScimServiceProvider(ctx context.Context, req *ScimServiceProviderCreateRequest) (*ScimServiceProvider, error) {
	body, err := c.doRequest(ctx, "POST", "/api/admin/scim/service-provider", req)
	if err != nil {
		return nil, err
	}

	var result ScimServiceProvider
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// GetClientScimServiceProvider retrieves the SCIM service provider configuration
// for an OIDC client. The token is returned decrypted.
func (c *Client) GetClientScimServiceProvider(ctx context.Context, clientID string) (*ScimServiceProvider, error) {
	body, err := c.doRequest(ctx, "GET", fmt.Sprintf("/api/admin/clients/%s/scim-service-provider", clientID), nil)
	if err != nil {
		return nil, err
	}

	var result ScimServiceProvider
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// UpdateScimServiceProvider updates an existing SCIM service provider configuration
func (c *Client) UpdateScimServiceProvider(ctx context.Context, id string, req *ScimServiceProviderCreateRequest) (*ScimServiceProvider, error) {
	body, err := c.doRequest(ctx, http.MethodPatch, "/api/admin/scim/service-provider/"+id, req)
	if err != nil {
		return nil, err
	}

	var result ScimServiceProvider
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// DeleteScimServiceProvider deletes a SCIM service provider configuration by ID.
func (c *Client) DeleteScimServiceProvider(ctx context.Context, id string) error {
	_, err := c.doRequest(ctx, "DELETE", "/api/admin/scim/service-provider/"+id, nil)
	return err
}

// API methods

// CreateAPI creates a new API, which starts without permissions
func (c *Client) CreateAPI(ctx context.Context, req *APICreateRequest) (*API, error) {
	return requestJSON[API](ctx, c, http.MethodPost, "/api/admin/apis", req)
}

// GetAPI retrieves an API by ID
func (c *Client) GetAPI(ctx context.Context, id string) (*API, error) {
	return requestJSON[API](ctx, c, http.MethodGet, "/api/admin/apis/"+id, nil)
}

// ListAPIs retrieves all APIs, including the API of Pocket ID itself
func (c *Client) ListAPIs(ctx context.Context) (*PaginatedResponse[API], error) {
	return listAllPages[API](ctx, c, "/api/admin/apis")
}

// UpdateAPI updates an existing API
func (c *Client) UpdateAPI(ctx context.Context, id string, req *APIUpdateRequest) (*API, error) {
	return requestJSON[API](ctx, c, http.MethodPatch, "/api/admin/apis/"+id, req)
}

// UpdateAPIPermissions replaces all permissions of an API
// Pocket ID matches them by key, so a permission that keeps its key also keeps its ID and the grants clients hold on it
func (c *Client) UpdateAPIPermissions(ctx context.Context, id string, permissions []APIPermissionInput) (*API, error) {
	req := map[string][]APIPermissionInput{"permissions": permissions}
	return requestJSON[API](ctx, c, http.MethodPut, "/api/admin/apis/"+id+"/permissions", req)
}

// UpdateAPICIMDAccess replaces whether clients registered through a Client ID Metadata Document may use an API, and which of its permissions they may request
func (c *Client) UpdateAPICIMDAccess(ctx context.Context, id string, enabled bool, permissionIDs []string) (*API, error) {
	req := map[string]any{"enabled": enabled, "permissionIds": permissionIDs}
	return requestJSON[API](ctx, c, http.MethodPut, "/api/admin/apis/"+id+"/cimd-access", req)
}

// DeleteAPI deletes an API together with its permissions and every client's access to it
// An API that is already gone is not an error
func (c *Client) DeleteAPI(ctx context.Context, id string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/admin/apis/"+id, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// clientIDSegment encodes a client ID the way Pocket ID accepts it in a path, as a client ID may contain slashes and other characters a path segment can't carry
func clientIDSegment(clientID string) string {
	return "~" + base64.RawURLEncoding.EncodeToString([]byte(clientID))
}

// ListClientAPIGrants returns the grants a client holds, one for each API it may request tokens for
func (c *Client) ListClientAPIGrants(ctx context.Context, clientID string) ([]ClientAPIGrant, error) {
	body, err := c.doRequest(ctx, http.MethodGet, "/api/admin/api-access/"+clientIDSegment(clientID)+"/apis", nil)
	if err != nil {
		return nil, err
	}

	var result []ClientAPIGrant
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return result, nil
}

// UpdateAPIClientGrant replaces the grant a client holds on an API and returns the grant Pocket ID stored
// Pocket ID rejects a grant the client can't hold, such as client access for a public client
func (c *Client) UpdateAPIClientGrant(ctx context.Context, apiID, clientID string, grant *APIClientGrant) (*APIClientGrant, error) {
	body, err := c.doRequest(ctx, http.MethodPut, "/api/admin/apis/"+apiID+"/clients/"+clientIDSegment(clientID), grant)
	if err != nil {
		return nil, err
	}

	var result APIClientGrant
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("error unmarshaling response: %w", err)
	}

	return &result, nil
}

// DeleteAPIClientGrant revokes the grant a client holds on an API
// A grant whose API or client is already gone is not an error
func (c *Client) DeleteAPIClientGrant(ctx context.Context, apiID, clientID string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/admin/apis/"+apiID+"/clients/"+clientIDSegment(clientID), nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// Custom scope methods

// CreateCustomScope creates a new custom scope
func (c *Client) CreateCustomScope(ctx context.Context, req *CustomScopeRequest) (*CustomScope, error) {
	return requestJSON[CustomScope](ctx, c, http.MethodPost, "/api/admin/custom-scopes", req)
}

// ListCustomScopes retrieves all custom scopes, which is the only way to read one
func (c *Client) ListCustomScopes(ctx context.Context) (*PaginatedResponse[CustomScope], error) {
	return listAllPages[CustomScope](ctx, c, "/api/admin/custom-scopes")
}

// UpdateCustomScope updates an existing custom scope, whose key can't change
func (c *Client) UpdateCustomScope(ctx context.Context, id string, req *CustomScopeRequest) (*CustomScope, error) {
	return requestJSON[CustomScope](ctx, c, http.MethodPatch, "/api/admin/custom-scopes/"+id, req)
}

// DeleteCustomScope deletes a custom scope, which Pocket ID refuses while a claim mapping policy still uses it
// A scope that is already gone is not an error
func (c *Client) DeleteCustomScope(ctx context.Context, id string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/admin/custom-scopes/"+id, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// Claim mapping policy methods

// CreateClaimMappingPolicy creates a new claim mapping policy
func (c *Client) CreateClaimMappingPolicy(ctx context.Context, req *ClaimMappingPolicyRequest) (*ClaimMappingPolicy, error) {
	return requestJSON[ClaimMappingPolicy](ctx, c, http.MethodPost, "/api/admin/claim-mapping-policies", req)
}

// GetClaimMappingPolicy retrieves a claim mapping policy by ID
func (c *Client) GetClaimMappingPolicy(ctx context.Context, id string) (*ClaimMappingPolicy, error) {
	return requestJSON[ClaimMappingPolicy](ctx, c, http.MethodGet, "/api/admin/claim-mapping-policies/"+id, nil)
}

// ListClaimMappingPolicies retrieves all claim mapping policies without their claim mappings, including the built-in policy
func (c *Client) ListClaimMappingPolicies(ctx context.Context) (*PaginatedResponse[ClaimMappingPolicy], error) {
	return listAllPages[ClaimMappingPolicy](ctx, c, "/api/admin/claim-mapping-policies")
}

// UpdateClaimMappingPolicy updates an existing claim mapping policy and replaces all of its claim mappings
func (c *Client) UpdateClaimMappingPolicy(ctx context.Context, id string, req *ClaimMappingPolicyRequest) (*ClaimMappingPolicy, error) {
	return requestJSON[ClaimMappingPolicy](ctx, c, http.MethodPatch, "/api/admin/claim-mapping-policies/"+id, req)
}

// DeleteClaimMappingPolicy deletes a claim mapping policy, whose clients then follow the default policy
// A policy that is already gone is not an error
func (c *Client) DeleteClaimMappingPolicy(ctx context.Context, id string) error {
	_, err := c.doRequest(ctx, http.MethodDelete, "/api/admin/claim-mapping-policies/"+id, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// SyncLdap triggers an LDAP synchronization. It returns an error if LDAP is not
// enabled or the sync fails.
func (c *Client) SyncLdap(ctx context.Context) error {
	_, err := c.doRequest(ctx, "POST", "/api/admin/application-configuration/sync-ldap", nil)
	return err
}

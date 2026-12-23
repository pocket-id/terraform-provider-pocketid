package client

import "encoding/json"

// ProblemDetails is the RFC 9457 body Pocket ID describes an error with
type ProblemDetails struct {
	Detail string `json:"detail"`
}

// PaginationInfo represents pagination metadata
type PaginationInfo struct {
	TotalPages   int `json:"totalPages"`
	TotalItems   int `json:"totalItems"`
	CurrentPage  int `json:"currentPage"`
	ItemsPerPage int `json:"itemsPerPage"`
}

// PaginatedResponse represents a paginated API response
type PaginatedResponse[T any] struct {
	Data       []T            `json:"data"`
	Pagination PaginationInfo `json:"pagination"`
}

// OIDCClient represents an OIDC client in Pocket ID
type OIDCClient struct {
	ID                                  string                `json:"id,omitempty"`
	Name                                string                `json:"name"`
	ClientType                          string                `json:"clientType,omitempty"`
	HasLogo                             bool                  `json:"hasLogo,omitempty"`
	CallbackURLs                        []string              `json:"callbackURLs"`
	LogoutCallbackURLs                  []string              `json:"logoutCallbackURLs,omitempty"`
	IsPublic                            bool                  `json:"isPublic"`
	RequiresReauthentication            bool                  `json:"requiresReauthentication,omitempty"`
	RequiresPushedAuthorizationRequests bool                  `json:"requiresPushedAuthorizationRequests"`
	LaunchURL                           string                `json:"launchURL,omitempty"`
	PkceEnabled                         bool                  `json:"pkceEnabled"`
	IsGroupRestricted                   bool                  `json:"isGroupRestricted"`
	Credentials                         OIDCClientCredentials `json:"credentials"`
	AllowedUserGroups                   []UserGroup           `json:"allowedUserGroups,omitempty"`
	HasDarkLogo                         bool                  `json:"hasDarkLogo,omitempty"`
	Notes                               string                `json:"notes"`
	BackchannelLogoutURL                string                `json:"backchannelLogoutURL"`
	SkipConsent                         bool                  `json:"skipConsent"`
	DeviceCodeEnabled                   bool                  `json:"deviceCodeEnabled"`
	TokenSigningAlg                     string                `json:"tokenSigningAlg"`
	AccessTokenDurationMinutes          int64                 `json:"accessTokenDurationMinutes"`
	RefreshTokenDurationMinutes         int64                 `json:"refreshTokenDurationMinutes"`
	ClaimMappingPolicyID                string                `json:"claimMappingPolicyId"`
	Disabled                            bool                  `json:"disabled"`

	// Secret Pocket ID generates on create when autoCreateClientSecret is
	// enabled. Only present in the create response.
	CreatedSecret *ClientSecretResponse `json:"createdSecret,omitempty"`
}

// OIDCClientCredentials represents federated identity credentials for an OIDC client
type OIDCClientCredentials struct {
	FederatedIdentities []OIDCClientFederatedIdentity `json:"federatedIdentities"`
}

// OIDCClientFederatedIdentity represents a federated identity configuration
type OIDCClientFederatedIdentity struct {
	Issuer           string            `json:"issuer"`
	Subject          string            `json:"subject,omitempty"`
	Audience         string            `json:"audience,omitempty"`
	JWKS             string            `json:"jwks,omitempty"`
	PublicKeys       []json.RawMessage `json:"publicKeys,omitempty"`
	ReplayProtection bool              `json:"replayProtection"`
}

// OIDCClientCreateRequest represents a request to create or update an OIDC client
type OIDCClientCreateRequest struct {
	Name                                string                `json:"name"`
	ClientID                            *string               `json:"id,omitempty"`
	CallbackURLs                        []string              `json:"callbackURLs"`
	LogoutCallbackURLs                  []string              `json:"logoutCallbackURLs"`
	IsPublic                            bool                  `json:"isPublic"`
	RequiresReauthentication            bool                  `json:"requiresReauthentication"`
	RequiresPushedAuthorizationRequests bool                  `json:"requiresPushedAuthorizationRequests"`
	LaunchURL                           *string               `json:"launchURL"`
	PkceEnabled                         bool                  `json:"pkceEnabled"`
	IsGroupRestricted                   bool                  `json:"isGroupRestricted"`
	Credentials                         OIDCClientCredentials `json:"credentials"`

	LogoURL     *string `json:"logoUrl,omitempty"`
	DarkLogoURL *string `json:"darkLogoUrl,omitempty"`

	// A nil setting is left out of the request, so Pocket ID applies its default on create and keeps the current value on update
	Notes                       *string `json:"notes,omitempty"`
	BackchannelLogoutURL        *string `json:"backchannelLogoutURL,omitempty"`
	SkipConsent                 *bool   `json:"skipConsent,omitempty"`
	DeviceCodeEnabled           *bool   `json:"deviceCodeEnabled,omitempty"`
	TokenSigningAlg             *string `json:"tokenSigningAlg,omitempty"`
	AccessTokenDurationMinutes  *int64  `json:"accessTokenDurationMinutes,omitempty"`
	RefreshTokenDurationMinutes *int64  `json:"refreshTokenDurationMinutes,omitempty"`
	ClaimMappingPolicyID        *string `json:"claimMappingPolicyId,omitempty"`
	Disabled                    *bool   `json:"disabled,omitempty"`
}

// ClientSecretRequest represents an optional request body for setting a custom
// client secret. If Secret is empty, the API generates a random secret instead.
type ClientSecretRequest struct {
	Secret string `json:"secret,omitempty"`
	// ExpiresAt is an RFC 3339 timestamp, and a secret without one never expires
	ExpiresAt *string `json:"expiresAt,omitempty"`
}

// ClientSecretResponse represents the response when generating a client secret.
type ClientSecretResponse struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// ClientSecret describes an OIDC client secret without its value, as returned
// by GET /api/admin/clients/{id}/secrets.
type ClientSecret struct {
	ID        string  `json:"id"`
	Prefix    string  `json:"prefix"`
	CreatedAt string  `json:"createdAt"`
	ExpiresAt *string `json:"expiresAt"`
	IsActive  bool    `json:"isActive"`
}

// UpdateAllowedUserGroupsRequest represents a request to update allowed user groups for a client
type UpdateAllowedUserGroupsRequest struct {
	UserGroupIDs []string `json:"userGroupIds"`
}

// User represents a user in Pocket ID
type User struct {
	ID            string        `json:"id,omitempty"`
	Username      string        `json:"username"`
	Email         string        `json:"email"`
	FirstName     string        `json:"firstName,omitempty"`
	LastName      string        `json:"lastName,omitempty"`
	DisplayName   string        `json:"displayName,omitempty"`
	EmailVerified bool          `json:"emailVerified"`
	IsAdmin       bool          `json:"isAdmin"`
	Locale        *string       `json:"locale,omitempty"`
	Disabled      bool          `json:"disabled"`
	UserGroups    []UserGroup   `json:"userGroups,omitempty"`
	CustomClaims  []CustomClaim `json:"customClaims,omitempty"`
	LdapID        *string       `json:"ldapId,omitempty"`
}

// UserCreateRequest represents a request to create or update a user
type UserCreateRequest struct {
	ID            string  `json:"id,omitempty"`
	Username      string  `json:"username"`
	Email         string  `json:"email"`
	FirstName     string  `json:"firstName"`
	LastName      string  `json:"lastName"`
	DisplayName   string  `json:"displayName"`
	EmailVerified bool    `json:"emailVerified"`
	IsAdmin       bool    `json:"isAdmin"`
	Locale        *string `json:"locale"`
	Disabled      bool    `json:"disabled"`
}

// UpdateUserGroupsRequest represents a request to update a user's groups
type UpdateUserGroupsRequest struct {
	UserGroupIDs []string `json:"userGroupIds"`
}

// UserGroup represents a user group in Pocket ID
type UserGroup struct {
	ID             string        `json:"id,omitempty"`
	Name           string        `json:"name"`
	FriendlyName   string        `json:"friendlyName"`
	Users          []User        `json:"users,omitempty"`
	AllowedClients []OIDCClient  `json:"allowedClients,omitempty"`
	UserCount      int           `json:"userCount,omitempty"`
	CustomClaims   []CustomClaim `json:"customClaims,omitempty"`
	LdapID         *string       `json:"ldapId,omitempty"`
	CreatedAt      string        `json:"createdAt,omitempty"`
	Notes          string        `json:"notes"`
}

// UserGroupCreateRequest represents a request to create or update a user group
// Nil notes are left out of the request, so Pocket ID keeps the current notes on update
type UserGroupCreateRequest struct {
	Name         string  `json:"name"`
	FriendlyName string  `json:"friendlyName"`
	Notes        *string `json:"notes,omitempty"`
}

// CustomClaim represents a custom claim for users or groups
type CustomClaim struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// AppConfigVariable represents a single key/value entry as returned by the
// application configuration endpoints.
type AppConfigVariable struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// APIKey represents an API key
type APIKey struct {
	ID                  string `json:"id,omitempty"`
	Name                string `json:"name"`
	Key                 string `json:"key,omitempty"`
	Description         string `json:"description,omitempty"`
	ExpiresAt           string `json:"expiresAt"`
	LastUsedAt          string `json:"lastUsedAt,omitempty"`
	CreatedAt           string `json:"createdAt,omitempty"`
	ExpirationEmailSent bool   `json:"expirationEmailSent"`
}

// ScimServiceProvider represents a SCIM service provider configuration attached to an OIDC client in Pocket ID
// Pocket ID never returns the token, only whether one is stored
type ScimServiceProvider struct {
	ID             string  `json:"id"`
	Endpoint       string  `json:"endpoint"`
	HasToken       bool    `json:"hasToken"`
	SkipCertVerify bool    `json:"skipCertVerify"`
	SkipGroups     bool    `json:"skipGroups"`
	Disabled       bool    `json:"disabled"`
	LastSyncedAt   *string `json:"lastSyncedAt"`
	CreatedAt      string  `json:"createdAt"`
}

// ScimServiceProviderCreateRequest represents a request to create or update a SCIM service provider configuration for an OIDC client
// An empty token removes the stored one
type ScimServiceProviderCreateRequest struct {
	Endpoint       string `json:"endpoint"`
	Token          string `json:"token"`
	ClientID       string `json:"clientId"`
	SkipCertVerify bool   `json:"skipCertVerify"`
	SkipGroups     bool   `json:"skipGroups"`
	Disabled       bool   `json:"disabled"`
}

// API represents a resource server that clients request access tokens for
type API struct {
	ID                    string          `json:"id"`
	Name                  string          `json:"name"`
	Resource              string          `json:"resource"`
	Permissions           []APIPermission `json:"permissions"`
	AllowCIMDClients      bool            `json:"allowCimdClients"`
	AccessTokenSigningAlg string          `json:"accessTokenSigningAlg"`
	CreatedAt             string          `json:"createdAt"`
}

// APIPermission represents a permission of an API, whose key is the scope clients request
type APIPermission struct {
	ID string `json:"id"`
	APIPermissionInput
	AllowedForCIMDClients bool `json:"allowedForCimdClients"`
}

// APIPermissionInput holds the properties of a permission that can be set
type APIPermissionInput struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Icon        string  `json:"icon"`
}

// APICreateRequest represents a request to create an API
type APICreateRequest struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
}

// APIUpdateRequest represents a request to update an API
// An empty signing algorithm follows the algorithm of the default key
type APIUpdateRequest struct {
	Name                  string `json:"name"`
	AccessTokenSigningAlg string `json:"accessTokenSigningAlg"`
}

// APIClientGrant represents what a client may request from an API, split by whether the tokens act for a user or for the client itself
type APIClientGrant struct {
	UserDelegatedAccess        bool     `json:"userDelegatedAccess"`
	ClientAccess               bool     `json:"clientAccess"`
	UserDelegatedPermissionIDs []string `json:"userDelegatedPermissionIds"`
	ClientPermissionIDs        []string `json:"clientPermissionIds"`
}

// ClientAPIGrant represents the grant a client holds on an API, as listed for the client
type ClientAPIGrant struct {
	API API `json:"api"`
	APIClientGrant
}

// CustomScope represents a scope that an admin defined, which claim mappings can release claims with
type CustomScope struct {
	ID string `json:"id"`
	CustomScopeRequest
	// Policies holds the names of the claim mapping policies that release claims with the scope, and is only set in a list
	Policies  []string `json:"policies"`
	CreatedAt string   `json:"createdAt"`
}

// CustomScopeRequest represents a request to create or update a custom scope
type CustomScopeRequest struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

// ClaimMappingPolicy represents a policy that decides which claims clients receive
type ClaimMappingPolicy struct {
	ID string `json:"id"`
	ClaimMappingPolicyRequest
	CreatedAt string `json:"createdAt"`
}

// ClaimMappingPolicyRequest represents a request to create or update a claim mapping policy
type ClaimMappingPolicyRequest struct {
	Name          string         `json:"name"`
	IsDefault     bool           `json:"isDefault"`
	ClaimMappings []ClaimMapping `json:"claimMappings"`
}

// ClaimMapping represents a claim of a policy, where its value comes from and where it is released
type ClaimMapping struct {
	ClaimName   string   `json:"claimName"`
	SourceType  string   `json:"sourceType"`
	SourceValue string   `json:"sourceValue"`
	Scope       []string `json:"scope"`
	AccessToken bool     `json:"accessToken"`
	IDToken     bool     `json:"idToken"`
	UserInfo    bool     `json:"userInfo"`
}

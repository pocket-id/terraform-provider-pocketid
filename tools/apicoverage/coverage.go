package main

// managedPaths lists the paths whose operations a resource or data source could use
// Pocket ID keeps most objects under /api/admin, but an API key belongs to the user who creates it
var managedPaths = []string{"/api/admin/", "/api/api-keys"}

// mapping describes how a resource or data source relates to the API
type mapping struct {
	// routes lists the operations a resource is built on except the ones that only read, or the operations a data source reads
	routes []string
	// nested puts the properties of a route under a name, for a route that only sets part of a resource, so its properties can't be mistaken for those of the resource itself
	nested map[string]string
	// renamed maps a property of the API to the attribute that manages it, for the names that differ by more than their case
	renamed map[string]string
	// unsupported lists the properties of the API that are left out on purpose, which never hides a property that renamed lists itself
	unsupported []string
	// providerOnly lists the attributes that no property of the API stands behind
	providerOnly []string
}

var mappings = map[string]mapping{
	"pocketid_api": {
		routes: []string{
			"POST /api/admin/apis",
			"PATCH /api/admin/apis/{id}",
			"DELETE /api/admin/apis/{id}",
			"PUT /api/admin/apis/{id}/permissions",
			"PUT /api/admin/apis/{id}/cimd-access",
		},
		nested: map[string]string{"PUT /api/admin/apis/{id}/cimd-access": "cimdAccess"},
		renamed: map[string]string{
			"cimdAccess.enabled":       "allow_cimd_clients",
			"cimdAccess.permissionIds": "permissions.allowed_for_cimd_clients",
		},
		// The key of a permission is its key in the map of permissions, so it has no attribute of its own
		unsupported: []string{"permissions.key"},
	},
	"pocketid_api_client_access": {
		routes: []string{
			"PUT /api/admin/apis/{id}/clients/{clientId}",
			"DELETE /api/admin/apis/{id}/clients/{clientId}",
		},
		// A permission set that is set stands for the access, and holds the keys of the permissions instead of their IDs
		renamed: map[string]string{
			"userDelegatedAccess":        "user_delegated_permissions",
			"userDelegatedPermissionIds": "user_delegated_permissions",
			"clientAccess":               "client_permissions",
			"clientPermissionIds":        "client_permissions",
		},
		// The API and the client are part of the path
		providerOnly: []string{"api_id", "client_id"},
	},
	"pocketid_application_config": {
		routes: []string{
			"PATCH /api/admin/application-configuration",
			"PUT /api/admin/application-assets/logo",
			"DELETE /api/admin/application-assets/logo",
			"PUT /api/admin/application-assets/email",
			"PUT /api/admin/application-assets/background",
			"DELETE /api/admin/application-assets/background",
			"PUT /api/admin/application-assets/favicon",
			"PUT /api/admin/application-assets/default-profile-picture",
			"DELETE /api/admin/application-assets/default-profile-picture",
		},
		// enabledFeatures only decides which pages the admin UI shows, and Pocket ID turns a feature back on while it's in use
		unsupported: []string{"enabledFeatures"},
		// The images are uploaded as files, so the API has no properties for them, and the write-only attributes are another way to set the passwords
		providerOnly: []string{"id", "logo", "dark_logo", "email_logo", "background_image", "favicon", "default_profile_picture", "smtp_password_wo", "smtp_password_wo_version", "ldap_bind_password_wo", "ldap_bind_password_wo_version"},
	},
	"pocketid_claim_mapping_policy": {
		routes: []string{
			"POST /api/admin/claim-mapping-policies",
			"PATCH /api/admin/claim-mapping-policies/{id}",
			"DELETE /api/admin/claim-mapping-policies/{id}",
		},
		renamed: map[string]string{"claimMappings.scope": "claim_mappings.scopes"},
		// The name of a claim is its key in the map of claim mappings, and Pocket ID ignores the other properties in a request, where they only exist because the type is shared with the response
		unsupported: []string{"claimMappings.claimName", "id", "createdAt", "claimCount", "clientCount"},
	},
	"pocketid_client": {
		routes: []string{
			"POST /api/admin/clients",
			"PATCH /api/admin/clients/{id}",
			"DELETE /api/admin/clients/{id}",
			"PUT /api/admin/clients/{id}/allowed-user-groups",
			"POST /api/admin/clients/{id}/secrets",
			"DELETE /api/admin/clients/{id}/secrets/{secretId}",
			"DELETE /api/admin/clients/{id}/logo",
		},
		nested: map[string]string{
			"PUT /api/admin/clients/{id}/allowed-user-groups": "allowedUserGroups",
			"POST /api/admin/clients/{id}/secrets":            "secret",
		},
		renamed: map[string]string{
			"id":                              "client_id",
			"isGroupRestricted":               "allowed_user_groups",
			"credentials.federatedIdentities": "federated_identities",
			"allowedUserGroups.userGroupIds":  "allowed_user_groups",
			"secret.secret":                   "client_secret",
			"secret.expiresAt":                "client_secret_expires_at",
			"secret.id":                       "client_secret_id",
		},
		// Pocket ID ignores these properties in a request, where they only exist because the type is shared with the response
		unsupported: []string{"hasLogo", "hasDarkLogo", "credentials.secrets"},
		// The write-only attributes are another way to set the secret
		providerOnly: []string{"client_secret_wo", "client_secret_wo_version"},
	},
	"pocketid_custom_scope": {
		routes: []string{
			"POST /api/admin/custom-scopes",
			"PATCH /api/admin/custom-scopes/{id}",
			"DELETE /api/admin/custom-scopes/{id}",
		},
		// Pocket ID ignores these properties in a request, where they only exist because the type is shared with the response
		unsupported: []string{"id", "createdAt", "policies"},
	},
	"pocketid_group": {
		routes: []string{
			"POST /api/admin/user-groups",
			"PATCH /api/admin/user-groups/{id}",
			"DELETE /api/admin/user-groups/{id}",
			"PUT /api/admin/custom-claims/user-group/{userGroupId}",
		},
		nested: map[string]string{"PUT /api/admin/custom-claims/user-group/{userGroupId}": "customClaims"},
	},
	"pocketid_ldap_sync": {
		routes:       []string{"POST /api/admin/application-configuration/sync-ldap"},
		providerOnly: []string{"id", "triggers", "synced_at"},
	},
	"pocketid_one_time_access_token": {
		routes: []string{"POST /api/admin/users/{id}/one-time-access-token"},
		// Pocket ID only returns the token, so the provider derives the rest
		providerOnly: []string{"id", "user_id", "expires_at", "created_at"},
	},
	"pocketid_scim_service_provider": {
		routes: []string{
			"POST /api/admin/scim/service-provider",
			"PATCH /api/admin/scim/service-provider/{id}",
			"DELETE /api/admin/scim/service-provider/{id}",
		},
		// The write-only attributes are another way to set the token
		providerOnly: []string{"token_wo", "token_wo_version"},
	},
	"data.pocketid_api": {
		// The data source searches the list for an API that is known by its URI, which returns the same properties
		routes: []string{"GET /api/admin/apis/{id}"},
		// The key of a permission is its key in the map of permissions, and nothing takes a permission by its id
		unsupported: []string{"permissions.key", "permissions.id"},
	},
	"data.pocketid_apis": {
		routes:      []string{"GET /api/admin/apis"},
		renamed:     map[string]string{"data": "apis"},
		unsupported: []string{"pagination", "data.permissions.key", "data.permissions.id"},
	},
	"data.pocketid_application_config": {
		// Pocket ID returns the settings as a list of key and value pairs, so their names come from the update instead
		routes: []string{"GET /api/admin/application-configuration", "PATCH /api/admin/application-configuration"},
		// The other properties describe the variables of the list, a data source can't read the passwords, and enabledFeatures only decides which pages the admin UI shows
		unsupported:  []string{"key", "value", "type", "isPublic", "envOverride", "smtpPassword", "ldapBindPassword", "enabledFeatures"},
		providerOnly: []string{"id"},
	},
	"data.pocketid_claim_mapping_policy": {
		// The data source searches the list for a policy that is known by its name, then reads the policy itself for its claim mappings
		routes:  []string{"GET /api/admin/claim-mapping-policies/{id}"},
		renamed: map[string]string{"claimMappings.scope": "claim_mappings.scopes"},
		// The name of a claim is its key in the map of claim mappings, and the counts only fill a tile of the admin UI
		unsupported: []string{"claimMappings.claimName", "claimCount", "clientCount"},
	},
	"data.pocketid_claim_mapping_policies": {
		routes:  []string{"GET /api/admin/claim-mapping-policies"},
		renamed: map[string]string{"data": "claim_mapping_policies"},
		// The counts only fill a tile of the admin UI
		unsupported: []string{"pagination", "data.claimCount", "data.clientCount"},
	},
	"data.pocketid_client": {
		routes: []string{"GET /api/admin/clients/{id}"},
		renamed: map[string]string{
			"allowedUserGroups.id":            "allowed_user_groups",
			"isGroupRestricted":               "allowed_user_groups",
			"credentials.federatedIdentities": "federated_identities",
		},
		// A group only needs its id, since the group data source reads the rest, pkceSupported only tells the admin UI to suggest PKCE, and the secrets never include their value
		unsupported: []string{"allowedUserGroups", "pkceSupported", "credentials.secrets"},
	},
	"data.pocketid_clients": {
		routes: []string{"GET /api/admin/clients"},
		renamed: map[string]string{
			"data":                                 "clients",
			"data.allowedUserGroups.id":            "clients.allowed_user_groups",
			"data.isGroupRestricted":               "clients.allowed_user_groups",
			"data.credentials.federatedIdentities": "clients.federated_identities",
		},
		unsupported: []string{"pagination", "data.allowedUserGroups", "data.pkceSupported", "data.credentials.secrets"},
	},
	"data.pocketid_custom_scopes": {
		routes:      []string{"GET /api/admin/custom-scopes"},
		renamed:     map[string]string{"data": "custom_scopes"},
		unsupported: []string{"pagination"},
	},
	"data.pocketid_group": {
		// The data source finds the group in the list, then reads the group itself for the properties the list leaves out
		routes:  []string{"GET /api/admin/user-groups/{id}"},
		renamed: map[string]string{"users.id": "users", "allowedClients.id": "allowed_clients"},
		// A member or client only needs its id, since their own data sources read the rest
		unsupported: []string{"users", "allowedClients"},
	},
	"data.pocketid_groups": {
		routes:  []string{"GET /api/admin/user-groups"},
		renamed: map[string]string{"data": "groups"},
		// userCount only fills a column of the admin UI
		unsupported: []string{"pagination", "data.userCount"},
	},
	"data.pocketid_user": {
		routes:  []string{"GET /api/admin/users/{id}"},
		renamed: map[string]string{"userGroups.id": "groups"},
		// emailVerificationDeadline only exists until a user who signed up verifies their email
		// emailUnconfirmed only decides whether Pocket ID mails login codes to the address, and email_verified already tells whether it can be trusted
		unsupported: []string{"userGroups", "emailVerificationDeadline", "emailUnconfirmed"},
	},
	"data.pocketid_users": {
		routes: []string{"GET /api/admin/users"},
		renamed: map[string]string{
			"data":               "users",
			"data.userGroups.id": "users.groups",
		},
		unsupported: []string{"pagination", "data.userGroups", "data.emailVerificationDeadline", "data.emailUnconfirmed"},
	},
	"pocketid_user": {
		routes: []string{
			"POST /api/admin/users",
			"PATCH /api/admin/users/{id}",
			"DELETE /api/admin/users/{id}",
			"PUT /api/admin/users/{id}/user-groups",
			"PUT /api/admin/users/{id}/profile-picture",
			"DELETE /api/admin/users/{id}/profile-picture",
			"PUT /api/admin/custom-claims/user/{userId}",
		},
		nested: map[string]string{
			"PUT /api/admin/users/{id}/user-groups":      "userGroups",
			"PUT /api/admin/custom-claims/user/{userId}": "customClaims",
		},
		renamed: map[string]string{"userGroupIds": "groups", "userGroups.userGroupIds": "groups"},
		// The profile picture is uploaded as a file, so the API has no property for it
		providerOnly: []string{"profile_picture"},
	},
}

// ignoredRoutes lists the operations that the provider leaves out on purpose
var ignoredRoutes = []string{
	// These read operations only serve the admin UI
	"GET /api/admin/api-access/{clientId}/assignable-apis",
	"GET /api/admin/apis/{id}/assignable-clients",
	"GET /api/admin/application-assets/default-profile-picture",
	"GET /api/admin/audit-logs/filters/client-names",
	"GET /api/admin/audit-logs/filters/users",
	"GET /api/admin/claim-mapping-policies/{id}/assignable-clients",
	"GET /api/admin/clients/{id}/preview/{userId}",
	"GET /api/admin/custom-claims/suggestions",
	"GET /api/admin/custom-scopes/keys",
	"GET /api/admin/logo-presets",
	"GET /api/admin/users/{id}/groups",
	"GET /api/admin/warnings",

	// These operations act once and leave nothing to manage
	"POST /api/admin/application-configuration/test-email",
	"POST /api/admin/claim-mapping-policies/preview",
	"POST /api/admin/clients/{id}/refresh",
	"POST /api/admin/scim/service-provider/{id}/sync",
	"POST /api/admin/users/{id}/one-time-access-email",

	// Audit logs are a history of events, which Terraform can neither declare nor usefully look up
	"GET /api/admin/audit-logs",

	// These list secrets and signup tokens without their values, so there is nothing to reference
	"GET /api/admin/clients/{id}/secrets",
	"GET /api/admin/signup-tokens",

	// Sessions, passkeys and the clients a user has authorized are created by the user signing in, so Terraform has nothing to declare
	"GET /api/admin/users/{id}/sessions",
	"DELETE /api/admin/users/{id}/sessions",
	"DELETE /api/admin/users/{id}/sessions/{sessionId}",
	"GET /api/admin/users/{id}/webauthn-credentials",
	"DELETE /api/admin/users/{id}/webauthn-credentials/{credentialId}",
	"GET /api/admin/users/{id}/authorized-clients",

	// Group members and allowed clients are managed on the user and the client, and managing them on the group as well would make the two fight
	"PUT /api/admin/user-groups/{id}/users",
	"POST /api/admin/user-groups/{id}/users",
	"DELETE /api/admin/user-groups/{id}/users/{userId}",
	"PUT /api/admin/user-groups/{id}/allowed-clients",

	// The access of a client to an API is declared with pocketid_api_client_access, and no other resource takes it as input, so there is nothing to look up
	"GET /api/admin/api-access/{clientId}/apis",
	"GET /api/admin/apis/{id}/clients",

	// The claim mapping policy of a client is set with claim_mapping_policy_id, and assigning or listing clients on the policy as well would duplicate it
	"GET /api/admin/claim-mapping-policies/{id}/clients",
	"POST /api/admin/claim-mapping-policies/{id}/clients/{clientId}",
	"DELETE /api/admin/claim-mapping-policies/{id}/clients/{clientId}",

	// pocketid_client sets its logos by URL, which Pocket ID downloads, so uploading a file adds nothing
	"POST /api/admin/clients/{id}/logo",
}

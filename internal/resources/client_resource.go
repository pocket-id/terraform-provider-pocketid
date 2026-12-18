package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                   = &clientResource{}
	_ resource.ResourceWithConfigure      = &clientResource{}
	_ resource.ResourceWithImportState    = &clientResource{}
	_ resource.ResourceWithValidateConfig = &clientResource{}
	_ resource.ResourceWithModifyPlan     = &clientResource{}
)

// NewClientResource is a helper function to simplify the provider implementation.
func NewClientResource() resource.Resource {
	return &clientResource{}
}

// clientResource is the resource implementation.
type clientResource struct {
	client *client.Client
}

// clientSecretPlanModifier keeps client_secret and client_secret_id at their prior values unless the secret is being replaced
// The replacement is only known after apply, while keeping the prior values in every other case avoids a spurious "known after apply" diff on unrelated updates
type clientSecretPlanModifier struct{}

func (m clientSecretPlanModifier) Description(context.Context) string {
	return "Keeps the prior value unless the client secret is being replaced."
}

func (m clientSecretPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m clientSecretPlanModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// A configured secret is planned as it is, and there is no prior value when creating
	if req.State.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}

	var config, plan, state clientResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || replacesClientSecret(&config, &plan, &state) {
		return
	}

	resp.PlanValue = req.StateValue
}

// replacesClientSecret reports whether an update gives the client a new secret
// The value and the expiry of a secret are fixed once it is created, so changing either of them needs a new secret, and so does a public client that becomes confidential
// A write-only secret is not stored, so its value can't be compared: changing client_secret_wo_version is what replaces it
func replacesClientSecret(config, plan, state *clientResourceModel) bool {
	if plan.IsPublic.ValueBool() {
		return false
	}
	secretChanged := !config.ClientSecret.IsNull() && !config.ClientSecret.Equal(state.ClientSecret)
	woVersionChanged := !config.ClientSecretWO.IsNull() && !config.ClientSecretWOVersion.Equal(state.ClientSecretWOVersion)
	expiryChanged := !config.ClientSecretExpiresAt.Equal(state.ClientSecretExpiresAt)
	return secretChanged || woVersionChanged || expiryChanged || state.IsPublic.ValueBool()
}

// configuredClientSecret returns the secret to send when creating or replacing one, from client_secret_wo or client_secret
// It is empty when neither is set, which asks Pocket ID to generate the secret
func configuredClientSecret(config *clientResourceModel) string {
	if !config.ClientSecretWO.IsNull() && !config.ClientSecretWO.IsUnknown() {
		return config.ClientSecretWO.ValueString()
	}
	if !config.ClientSecret.IsNull() && !config.ClientSecret.IsUnknown() {
		return config.ClientSecret.ValueString()
	}
	return ""
}

// clientResourceModel maps the resource schema data.
type clientResourceModel struct {
	ID                                  types.String `tfsdk:"id"`
	Name                                types.String `tfsdk:"name"`
	ClientID                            types.String `tfsdk:"client_id"`
	CallbackURLs                        types.List   `tfsdk:"callback_urls"`
	LogoutCallbackURLs                  types.List   `tfsdk:"logout_callback_urls"`
	IsPublic                            types.Bool   `tfsdk:"is_public"`
	PkceEnabled                         types.Bool   `tfsdk:"pkce_enabled"`
	AllowedUserGroups                   types.Set    `tfsdk:"allowed_user_groups"`
	HasLogo                             types.Bool   `tfsdk:"has_logo"`
	HasDarkLogo                         types.Bool   `tfsdk:"has_dark_logo"`
	LogoURL                             types.String `tfsdk:"logo_url"`
	DarkLogoURL                         types.String `tfsdk:"dark_logo_url"`
	RequiresReauthentication            types.Bool   `tfsdk:"requires_reauthentication"`
	RequiresPushedAuthorizationRequests types.Bool   `tfsdk:"requires_pushed_authorization_requests"`
	LaunchURL                           types.String `tfsdk:"launch_url"`
	FederatedIdentities                 types.List   `tfsdk:"federated_identities"`
	ClientSecret                        types.String `tfsdk:"client_secret"`
	ClientSecretID                      types.String `tfsdk:"client_secret_id"`
	ClientSecretExpiresAt               types.String `tfsdk:"client_secret_expires_at"`
	ClientSecretWO                      types.String `tfsdk:"client_secret_wo"`
	ClientSecretWOVersion               types.Int64  `tfsdk:"client_secret_wo_version"`
	Notes                               types.String `tfsdk:"notes"`
	BackchannelLogoutURL                types.String `tfsdk:"backchannel_logout_url"`
	SkipConsent                         types.Bool   `tfsdk:"skip_consent"`
	DeviceCodeEnabled                   types.Bool   `tfsdk:"device_code_enabled"`
	TokenSigningAlg                     types.String `tfsdk:"token_signing_alg"`
	AccessTokenDurationMinutes          types.Int64  `tfsdk:"access_token_duration_minutes"`
	RefreshTokenDurationMinutes         types.Int64  `tfsdk:"refresh_token_duration_minutes"`
	ClaimMappingPolicyID                types.String `tfsdk:"claim_mapping_policy_id"`
	Disabled                            types.Bool   `tfsdk:"disabled"`
}

// clientFederatedIdentityModel maps a single federated identity nested object.
type clientFederatedIdentityModel struct {
	Issuer           types.String `tfsdk:"issuer"`
	Subject          types.String `tfsdk:"subject"`
	Audience         types.String `tfsdk:"audience"`
	JWKS             types.String `tfsdk:"jwks"`
	PublicKeys       types.List   `tfsdk:"public_keys"`
	ReplayProtection types.Bool   `tfsdk:"replay_protection"`
}

// federatedIdentityAttrTypes is the attribute-type map for a federated identity object.
var federatedIdentityAttrTypes = map[string]attr.Type{
	"issuer":            types.StringType,
	"subject":           types.StringType,
	"audience":          types.StringType,
	"jwks":              types.StringType,
	"public_keys":       types.ListType{ElemType: jsontypes.NormalizedType{}},
	"replay_protection": types.BoolType,
}

// Metadata returns the resource type name.
func (r *clientResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_client"
}

// Schema defines the schema for the resource.
func (r *clientResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an OIDC client in Pocket ID.",
		MarkdownDescription: `Manages an OIDC client in Pocket ID. OIDC clients are applications that can authenticate users through Pocket ID.

~> **Note** The client secret is only available during resource creation and cannot be retrieved later. Store it securely.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the OIDC client.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The display name of the OIDC client.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 50),
				},
			},
			"client_id": schema.StringAttribute{
				Description: "The client ID to use for the OIDC client. If not set, one will be generated. Must be between 2 and 128 characters.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 128), // Matches the API binding (min=2, max=128)
				},
			},
			"client_secret": schema.StringAttribute{
				Description: "The client secret for non-public clients. Only available during resource creation for non-public clients." +
					"When specified, it must have at least a length of 16 and consist only of printable ASCII characters." +
					"It is recommended to leave this empty and let Pocket ID automatically generate a secret.",
				Optional:  true,
				Computed:  true,
				Sensitive: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(16), // Matches the API binding (min=16)
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[\x20-\x7E]+$`),
						"Client secret must contain only printable ASCII characters",
					),
				},
				PlanModifiers: []planmodifier.String{
					clientSecretPlanModifier{},
				},
			},
			"client_secret_wo": schema.StringAttribute{
				Description: "Write-only client secret for non-public clients. The value is sent to Pocket ID but " +
					"never stored in the plan or state. Requires Terraform 1.11 or later. Change " +
					"client_secret_wo_version to replace it. It must have at least a length of 16 and consist " +
					"only of printable ASCII characters. Conflicts with client_secret.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(16), // Matches the API binding (min=16)
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[\x20-\x7E]+$`),
						"Client secret must contain only printable ASCII characters",
					),
				},
			},
			"client_secret_wo_version": schema.Int64Attribute{
				Description: "Version of client_secret_wo. Because a write-only value is not stored, " +
					"changing this number is the only way to replace the secret with a new value. Requires client_secret_wo.",
				Optional: true,
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"client_secret_id": schema.StringAttribute{
				Description: "Identifier of the client secret currently tracked by Terraform, used to revoke the " +
					"previous secret when client_secret is rotated.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					clientSecretPlanModifier{},
				},
			},
			"client_secret_expires_at": schema.StringAttribute{
				Description: "RFC 3339 timestamp after which the client secret stops working, for example 2027-01-01T00:00:00Z. " +
					"When not set, the secret never expires. The expiry of a secret can't be changed, so changing this " +
					"attribute replaces the secret, and one that Pocket ID generated gets a new value.",
				Optional: true,
			},
			"callback_urls": schema.ListAttribute{
				Description: "List of allowed callback URLs for the OIDC client.",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.ValueStringsAre(urlValidator{}),
				},
			},
			"logout_callback_urls": schema.ListAttribute{
				Description: "List of allowed logout callback URLs for the OIDC client.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.List{
					listvalidator.ValueStringsAre(urlValidator{}),
				},
			},
			"is_public": schema.BoolAttribute{
				Description: "Whether this is a public client (no client secret). Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"requires_reauthentication": schema.BoolAttribute{
				Description: "Whether this client requires reauthentication for certain flows. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"requires_pushed_authorization_requests": schema.BoolAttribute{
				Description: "Whether this client requires Pushed Authorization Requests (PAR, RFC 9126). Defaults to false. " +
					"Applies to confidential clients only — Pocket ID coerces this to false for public clients (is_public = true).",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"launch_url": schema.StringAttribute{
				Description: "Optional launch URL associated with the client.",
				Optional:    true,
				Computed:    true,
			},
			"federated_identities": schema.ListNestedAttribute{
				Description: "List of federated identities (workload identity federation) allowed to authenticate as this client.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"issuer": schema.StringAttribute{
							Description: "The issuer of the federated identity token.",
							Required:    true,
						},
						"subject": schema.StringAttribute{
							Description: "The expected subject of the federated identity token.",
							Optional:    true,
						},
						"audience": schema.StringAttribute{
							Description: "The expected audience of the federated identity token.",
							Optional:    true,
						},
						"jwks": schema.StringAttribute{
							Description: "URL of the JWKS used to validate the federated identity token. When neither this nor " +
								"public_keys is set, Pocket ID fetches /.well-known/jwks.json from the issuer.",
							Optional: true,
						},
						"public_keys": schema.ListAttribute{
							Description: "Public keys used to validate the federated identity token, each a JSON Web Key (JWK) " +
								"with a kid. Use this instead of jwks when the issuer does not publish its keys.",
							Optional:    true,
							ElementType: jsontypes.NormalizedType{},
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
								listvalidator.NoNullValues(),
							},
						},
						"replay_protection": schema.BoolAttribute{
							Description: "Whether a federated identity token can be used only once. Defaults to false.",
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
						},
					},
				},
			},
			"pkce_enabled": schema.BoolAttribute{
				Description: "Whether PKCE is enabled for this client. Defaults to true.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"allowed_user_groups": schema.SetAttribute{
				Description: "Set of user group IDs that are allowed to use this client. If empty, all users can use this client.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"has_logo": schema.BoolAttribute{
				Description: "Whether the client has a logo configured.",
				Computed:    true,
			},
			"has_dark_logo": schema.BoolAttribute{
				Description: "Whether the client has a dark-mode logo configured.",
				Computed:    true,
			},
			"logo_url": schema.StringAttribute{
				Description: "URL of the client's logo, downloaded by Pocket ID. When not set, a logo added outside " +
					"Terraform is left untouched; removing a URL that Terraform set deletes the logo.",
				Optional: true,
			},
			"dark_logo_url": schema.StringAttribute{
				Description: "URL of the client's dark-mode logo, downloaded by Pocket ID. When not set, a logo added " +
					"outside Terraform is left untouched; removing a URL that Terraform set deletes the logo.",
				Optional: true,
			},
			"notes": schema.StringAttribute{
				Description: "Notes about the client, which only admins see.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"backchannel_logout_url": schema.StringAttribute{
				Description: "URL Pocket ID sends a logout token to when a user loses access to the client " +
					"(OpenID Connect Back-Channel Logout). Public clients need an HTTPS URL.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"skip_consent": schema.BoolAttribute{
				Description: "Whether users sign in to this client without being asked for their consent. Only use this for clients you trust.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"device_code_enabled": schema.BoolAttribute{
				Description: "Whether this client may use the device authorization grant, which lets TVs and command-line tools sign in with a code.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"token_signing_alg": schema.StringAttribute{
				Description: "Algorithm that signs the ID tokens, logout tokens and access tokens this client receives, " +
					"such as RS256 or ES384. An empty string follows the algorithm of the instance's default key.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"access_token_duration_minutes": schema.Int64Attribute{
				Description: "Lifetime of the access tokens issued to this client, in minutes.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1), // Pocket ID replaces 0 with its default
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseNonNullStateForUnknown(),
				},
			},
			"refresh_token_duration_minutes": schema.Int64Attribute{
				Description: "Lifetime of the refresh tokens issued to this client, in minutes. It restarts whenever the client refreshes its tokens.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1), // Pocket ID replaces 0 with its default
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseNonNullStateForUnknown(),
				},
			},
			"claim_mapping_policy_id": schema.StringAttribute{
				Description: "ID of the claim mapping policy that decides which claims this client's tokens carry. " +
					"An empty string follows the default policy.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"disabled": schema.BoolAttribute{
				Description: "Whether the client is disabled. Nobody can sign in to a disabled client, " +
					"while its settings, groups and secrets are kept.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseNonNullStateForUnknown(),
				},
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *clientResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = client
}

// ValidateConfig rejects configurations the API would silently coerce, giving a
// clear plan-time error instead of an inconsistent-result error after apply.
func (r *clientResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config clientResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Pocket ID coerces requires_pushed_authorization_requests to false for
	// public clients, so true + is_public is never satisfiable.
	if config.IsPublic.ValueBool() && config.RequiresPushedAuthorizationRequests.ValueBool() {
		resp.Diagnostics.AddAttributeError(
			path.Root("requires_pushed_authorization_requests"),
			"Invalid PAR configuration",
			"requires_pushed_authorization_requests can only be true for confidential clients. "+
				"Set is_public = false to use Pushed Authorization Requests.",
		)
	}

	// Public clients have no secret, so a configured client_secret would be
	// silently dropped by Create, producing an inconsistent-result error.
	if config.IsPublic.ValueBool() && !config.ClientSecret.IsNull() && !config.ClientSecret.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret"),
			"Invalid client secret configuration",
			"client_secret can only be set for confidential clients. Set is_public = false to use a custom client secret.",
		)
	}

	// A public client has no secret that could expire, so the expiry would be ignored without a word
	if config.IsPublic.ValueBool() && !config.ClientSecretExpiresAt.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret_expires_at"),
			"Invalid client secret configuration",
			"client_secret_expires_at can only be set for confidential clients. Set is_public = false to use a client secret.",
		)
	}

	if config.IsPublic.ValueBool() && !config.ClientSecretWO.IsNull() && !config.ClientSecretWO.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret_wo"),
			"Invalid client secret configuration",
			"client_secret_wo can only be set for confidential clients. Set is_public = false to use a custom client secret.",
		)
	}

	if !config.ClientSecretWO.IsNull() && !config.ClientSecret.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret_wo"),
			"Conflicting client secret configuration",
			"client_secret_wo cannot be set together with client_secret.",
		)
	}

	if !config.ClientSecretWOVersion.IsNull() && config.ClientSecretWO.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret_wo_version"),
			"Invalid client secret configuration",
			"client_secret_wo_version requires client_secret_wo to be set.",
		)
	}
}

// ModifyPlan plans client_secret as null when client_secret_wo supplies the secret, which is never stored
// Without this the attribute would be "known after apply" when creating the client or replacing its secret
func (r *clientResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}

	var woSecret types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret_wo"), &woSecret)...)
	if resp.Diagnostics.HasError() || woSecret.IsNull() {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("client_secret"), types.StringNull())...)
}

// Create creates the resource and sets the initial Terraform state.
func (r *clientResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// Retrieve values from plan
	var plan clientResourceModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)

	// The configuration tells which optional settings are managed
	var config clientResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Convert from Terraform types to Go types
	var callbackURLs []string
	diags = plan.CallbackURLs.ElementsAs(ctx, &callbackURLs, false)
	resp.Diagnostics.Append(diags...)

	var logoutCallbackURLs []string
	if !plan.LogoutCallbackURLs.IsNull() {
		diags = plan.LogoutCallbackURLs.ElementsAs(ctx, &logoutCallbackURLs, false)
		resp.Diagnostics.Append(diags...)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Build the create request using helper
	createReq := buildCreateRequestFromPlan(ctx, &plan, &config)
	if !plan.ClientID.IsNull() && !plan.ClientID.IsUnknown() && plan.ClientID.ValueString() != "" {
		cid := plan.ClientID.ValueString()
		createReq.ClientID = &cid
	}

	tflog.Debug(ctx, "Creating OIDC client", map[string]any{
		"name":     createReq.Name,
		"isPublic": createReq.IsPublic,
	})

	clientResp, err := r.client.CreateClient(ctx, createReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating OIDC client",
			"Could not create OIDC client, unexpected error: "+err.Error(),
		)
		return
	}

	tflog.Debug(ctx, "Created OIDC client", map[string]any{
		"id": clientResp.ID,
	})

	// Map API response to Terraform model and preserve fields
	apiModel := mapAPIClientToModel(ctx, clientResp)
	plan.ID = apiModel.ID
	plan.HasLogo = apiModel.HasLogo
	plan.RequiresReauthentication = apiModel.RequiresReauthentication
	plan.FederatedIdentities = apiModel.FederatedIdentities
	plan.LaunchURL = apiModel.LaunchURL
	plan.RequiresPushedAuthorizationRequests = types.BoolValue(clientResp.RequiresPushedAuthorizationRequests)
	resolveClientSettings(&plan, clientResp)

	// Generate client secret for non-public clients
	if !plan.IsPublic.ValueBool() {
		tflog.Debug(ctx, "Generating client secret for non-public client")
		secret, err := r.client.GenerateClientSecret(ctx, clientResp.ID, configuredClientSecret(&config), plan.ClientSecretExpiresAt.ValueStringPointer())
		if err != nil {
			// Try to clean up the created client
			_ = r.client.DeleteClient(ctx, clientResp.ID)
			resp.Diagnostics.AddError(
				"Error generating client secret",
				"Could not generate client secret, the client was deleted. Error: "+err.Error(),
			)
			return
		}
		// Revoke the secret Pocket ID created alongside the client, otherwise it
		// stays valid without Terraform tracking it.
		if clientResp.CreatedSecret != nil {
			if err := r.client.DeleteClientSecret(ctx, clientResp.ID, clientResp.CreatedSecret.ID); err != nil {
				_ = r.client.DeleteClient(ctx, clientResp.ID)
				resp.Diagnostics.AddError(
					"Error revoking auto-created client secret",
					"Could not revoke the client secret created by Pocket ID, the client was deleted. Error: "+err.Error(),
				)
				return
			}
		}
		plan.ClientSecret = types.StringValue(secret.Secret)
		if !config.ClientSecretWO.IsNull() {
			// The write-only value must never reach state
			plan.ClientSecret = types.StringNull()
		}
		plan.ClientSecretID = types.StringValue(secret.ID)
	} else {
		plan.ClientSecret = types.StringNull()
		plan.ClientSecretID = types.StringNull()
	}

	// Handle allowed user groups
	if !plan.AllowedUserGroups.IsNull() && !plan.AllowedUserGroups.IsUnknown() {
		var groupIDs []string
		diags = plan.AllowedUserGroups.ElementsAs(ctx, &groupIDs, false)
		resp.Diagnostics.Append(diags...)
		if !resp.Diagnostics.HasError() && len(groupIDs) > 0 {
			tflog.Debug(ctx, "Updating allowed user groups", map[string]any{
				"groups": groupIDs,
			})
			err = r.client.UpdateClientAllowedUserGroups(ctx, clientResp.ID, groupIDs)
			if err != nil {
				// Try to clean up the created client
				_ = r.client.DeleteClient(ctx, clientResp.ID)
				resp.Diagnostics.AddError(
					"Error updating allowed user groups",
					"Could not update allowed user groups, the client was deleted. Error: "+err.Error(),
				)
				return
			}
		}
	}

	// Set the logos. Pocket ID creates the client before downloading a logo
	// and returns no ID when the download fails, so the URLs are sent in an
	// update where a failure can still be cleaned up.
	if !plan.LogoURL.IsNull() || !plan.DarkLogoURL.IsNull() {
		logoReq := buildCreateRequestFromPlan(ctx, &plan, &config)
		logoReq.LogoURL = plan.LogoURL.ValueStringPointer()
		logoReq.DarkLogoURL = plan.DarkLogoURL.ValueStringPointer()
		if _, err := r.client.UpdateClient(ctx, clientResp.ID, logoReq); err != nil {
			// Try to clean up the created client
			_ = r.client.DeleteClient(ctx, clientResp.ID)
			resp.Diagnostics.AddError(
				"Error setting client logo",
				"Could not set the client logo, the client was deleted. Error: "+err.Error(),
			)
			return
		}
	}
	noURL := types.StringNull()
	plan.HasLogo = logoFlag(plan.LogoURL, noURL, clientResp.HasLogo)
	plan.HasDarkLogo = logoFlag(plan.DarkLogoURL, noURL, clientResp.HasDarkLogo)

	// Set the state
	diags = resp.State.Set(ctx, &plan)
	resp.Diagnostics.Append(diags...)
}

// Read refreshes the Terraform state with the latest data.
func (r *clientResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	// Get current state
	var state clientResourceModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading OIDC client", map[string]any{
		"id": state.ID.ValueString(),
	})

	// Get client from API
	clientResp, err := r.client.GetClient(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading OIDC client",
			"Could not read OIDC client ID "+state.ID.ValueString()+": "+err.Error(),
		)
		return
	}

	// Update state from API response
	state.Name = types.StringValue(clientResp.Name)
	state.IsPublic = types.BoolValue(clientResp.IsPublic)
	state.PkceEnabled = types.BoolValue(clientResp.PkceEnabled)
	state.HasLogo = types.BoolValue(clientResp.HasLogo)
	state.HasDarkLogo = types.BoolValue(clientResp.HasDarkLogo)
	state.RequiresReauthentication = types.BoolValue(clientResp.RequiresReauthentication)
	state.RequiresPushedAuthorizationRequests = types.BoolValue(clientResp.RequiresPushedAuthorizationRequests)
	state.FederatedIdentities = federatedIdentitiesToList(ctx, clientResp.Credentials.FederatedIdentities)
	setClientSettings(&state, clientResp)
	if clientResp.LaunchURL != "" {
		state.LaunchURL = types.StringValue(clientResp.LaunchURL)
	} else {
		state.LaunchURL = types.StringNull()
	}

	// Update callback URLs
	callbackURLs, diags := types.ListValueFrom(ctx, types.StringType, clientResp.CallbackURLs)
	resp.Diagnostics.Append(diags...)
	state.CallbackURLs = callbackURLs

	// Update logout callback URLs
	if len(clientResp.LogoutCallbackURLs) > 0 {
		logoutCallbackURLs, diags := types.ListValueFrom(ctx, types.StringType, clientResp.LogoutCallbackURLs)
		resp.Diagnostics.Append(diags...)
		state.LogoutCallbackURLs = logoutCallbackURLs
	} else {
		state.LogoutCallbackURLs = types.ListNull(types.StringType)
	}

	// Update allowed user groups. The API returns these in an arbitrary order, so
	// they are modelled as a set and compared without regard to ordering.
	if len(clientResp.AllowedUserGroups) > 0 {
		var groupIDs []string
		for _, group := range clientResp.AllowedUserGroups {
			groupIDs = append(groupIDs, group.ID)
		}
		allowedGroups, diags := types.SetValueFrom(ctx, types.StringType, groupIDs)
		resp.Diagnostics.Append(diags...)
		state.AllowedUserGroups = allowedGroups
	} else if state.AllowedUserGroups.IsNull() || len(state.AllowedUserGroups.Elements()) > 0 {
		state.AllowedUserGroups = types.SetNull(types.StringType)
	}

	// Pocket ID does not return logo URLs. A logo managed by Terraform that
	// is gone from the server (deleted in the UI) drops its URL from state, so
	// the next plan sets it again.
	if !clientResp.HasLogo {
		state.LogoURL = types.StringNull()
	}
	if !clientResp.HasDarkLogo {
		state.DarkLogoURL = types.StringNull()
	}

	// Note: client_secret is not updated from Read as it's only available during creation

	// Set the state
	diags = resp.State.Set(ctx, &state)
	resp.Diagnostics.Append(diags...)
}

// logoFlag returns has_logo / has_dark_logo after an apply. The value in an
// update response can predate a logo download, so a logo Terraform set or
// removed is reported from the configuration; otherwise the server's value.
func logoFlag(url, priorURL types.String, server bool) types.Bool {
	switch {
	case !url.IsNull():
		return types.BoolValue(true)
	case !priorURL.IsNull():
		return types.BoolValue(false)
	default:
		return types.BoolValue(server)
	}
}

func (r *clientResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Retrieve values from plan
	var plan clientResourceModel
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)

	// Retrieve current state
	var state clientResourceModel
	diags = req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)

	// The configuration tells which optional settings are managed
	var config clientResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Update the client
	updateReq := buildCreateRequestFromPlan(ctx, &plan, &config)

	// Send a logo URL only when it changed, so Pocket ID doesn't download the image again
	if !plan.LogoURL.IsNull() && !plan.LogoURL.Equal(state.LogoURL) {
		updateReq.LogoURL = plan.LogoURL.ValueStringPointer()
	}
	if !plan.DarkLogoURL.IsNull() && !plan.DarkLogoURL.Equal(state.DarkLogoURL) {
		updateReq.DarkLogoURL = plan.DarkLogoURL.ValueStringPointer()
	}

	tflog.Debug(ctx, "Updating OIDC client", map[string]any{
		"id":   plan.ID.ValueString(),
		"name": updateReq.Name,
	})

	clientResp, err := r.client.UpdateClient(ctx, plan.ID.ValueString(), updateReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating OIDC client",
			"Could not update OIDC client, unexpected error: "+err.Error(),
		)
		return
	}

	// Delete logos whose URL was removed from the configuration
	if plan.LogoURL.IsNull() && !state.LogoURL.IsNull() {
		if err := r.client.DeleteClientLogo(ctx, plan.ID.ValueString(), true); err != nil {
			resp.Diagnostics.AddError("Error deleting client logo", "Could not delete the client logo: "+err.Error())
			return
		}
	}
	if plan.DarkLogoURL.IsNull() && !state.DarkLogoURL.IsNull() {
		if err := r.client.DeleteClientLogo(ctx, plan.ID.ValueString(), false); err != nil {
			resp.Diagnostics.AddError("Error deleting client logo", "Could not delete the client dark logo: "+err.Error())
			return
		}
	}

	// Update state values
	plan.HasLogo = logoFlag(plan.LogoURL, state.LogoURL, clientResp.HasLogo)
	plan.HasDarkLogo = logoFlag(plan.DarkLogoURL, state.DarkLogoURL, clientResp.HasDarkLogo)
	plan.RequiresReauthentication = types.BoolValue(clientResp.RequiresReauthentication)
	plan.FederatedIdentities = federatedIdentitiesToList(ctx, clientResp.Credentials.FederatedIdentities)
	plan.RequiresPushedAuthorizationRequests = types.BoolValue(clientResp.RequiresPushedAuthorizationRequests)
	resolveClientSettings(&plan, clientResp)
	if clientResp.LaunchURL != "" {
		plan.LaunchURL = types.StringValue(clientResp.LaunchURL)
	} else {
		plan.LaunchURL = types.StringNull()
	}

	// Handle allowed user groups
	var plannedGroupIDs []string
	if !plan.AllowedUserGroups.IsNull() && !plan.AllowedUserGroups.IsUnknown() {
		diags = plan.AllowedUserGroups.ElementsAs(ctx, &plannedGroupIDs, false)
		resp.Diagnostics.Append(diags...)
	}

	var currentGroupIDs []string
	if !state.AllowedUserGroups.IsNull() {
		diags = state.AllowedUserGroups.ElementsAs(ctx, &currentGroupIDs, false)
		resp.Diagnostics.Append(diags...)
	}

	if !resp.Diagnostics.HasError() {
		// Check if groups have changed
		groupsChanged := false
		if len(plannedGroupIDs) != len(currentGroupIDs) {
			groupsChanged = true
		} else {
			// Check if group IDs are different
			groupMap := make(map[string]bool)
			for _, id := range currentGroupIDs {
				groupMap[id] = true
			}
			for _, id := range plannedGroupIDs {
				if !groupMap[id] {
					groupsChanged = true
					break
				}
			}
		}

		if groupsChanged {
			tflog.Debug(ctx, "Updating allowed user groups", map[string]any{
				"groups": plannedGroupIDs,
			})
			err = r.client.UpdateClientAllowedUserGroups(ctx, plan.ID.ValueString(), plannedGroupIDs)
			if err != nil {
				resp.Diagnostics.AddError(
					"Error updating allowed user groups",
					"Could not update allowed user groups: "+err.Error(),
				)
				return
			}
		}
	}

	// The client secret cannot be retrieved after creation, so the value from state is preserved unless the secret is replaced
	if replacesClientSecret(&config, &plan, &state) {
		tflog.Debug(ctx, "Rotating client secret", map[string]any{
			"id": plan.ID.ValueString(),
		})
		// Pocket ID generates the secret when none is configured, which is requested with an empty value
		secret, err := r.client.GenerateClientSecret(ctx, plan.ID.ValueString(), configuredClientSecret(&config), config.ClientSecretExpiresAt.ValueStringPointer())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error updating client secret",
				"Could not update client secret: "+err.Error(),
			)
			return
		}
		plan.ClientSecret = types.StringValue(secret.Secret)
		plan.ClientSecretID = types.StringValue(secret.ID)

		// The new secret is live at this point. Revoke the one it replaced, so
		// a rotation does not leave the previous credential usable. Failing to
		// revoke is reported as a warning rather than an error: the rotation
		// itself succeeded, and erroring here would lose the new secret's ID
		// and make the next rotation unable to clean up either.
		previousID := state.ClientSecretID
		if !previousID.IsNull() && previousID.ValueString() != "" {
			if err := r.client.DeleteClientSecret(ctx, plan.ID.ValueString(), previousID.ValueString()); err != nil {
				resp.Diagnostics.AddWarning(
					"Previous client secret was not revoked",
					fmt.Sprintf(
						"The client secret was rotated, but the previous secret (id %s) could not be revoked "+
							"and is still usable. Revoke it in the Pocket ID UI. Error: %s",
						previousID.ValueString(), err.Error(),
					),
				)
			}
		}
	} else {
		plan.ClientSecret = state.ClientSecret
		plan.ClientSecretID = state.ClientSecretID
	}
	if !config.ClientSecretWO.IsNull() {
		// The write-only value must never reach state, nor a secret stored before switching to it
		plan.ClientSecret = types.StringNull()
	}

	// Set the state
	diags = resp.State.Set(ctx, &plan)
	resp.Diagnostics.Append(diags...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *clientResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Retrieve values from state
	var state clientResourceModel
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting OIDC client", map[string]any{
		"id": state.ID.ValueString(),
	})

	// Delete the client
	err := r.client.DeleteClient(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting OIDC client",
			"Could not delete OIDC client, unexpected error: "+err.Error(),
		)
		return
	}

	tflog.Debug(ctx, "Deleted OIDC client", map[string]any{
		"id": state.ID.ValueString(),
	})
}

// ImportState imports an existing resource into Terraform.
func (r *clientResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Retrieve import ID and set it as the resource ID
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// urlValidator validates that a string is a valid URL
type urlValidator struct{}

func (v urlValidator) Description(ctx context.Context) string {
	return "string must be a valid URL"
}

func (v urlValidator) MarkdownDescription(ctx context.Context) string {
	return "string must be a valid URL"
}

func (v urlValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := strings.TrimSpace(req.ConfigValue.ValueString())

	// Reject empty strings after trimming
	if value == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"invalid callback URL",
			"Callback URL must not be empty",
		)
		return
	}

	// Allow wildcard patterns containing '*'
	if strings.Contains(value, "*") {
		return
	}

	// Parse and require a scheme and some content (host or path)
	u, err := url.Parse(value)
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"invalid callback URL",
			fmt.Sprintf("The value %q is not a valid URL: %s", value, err),
		)
		return
	}

	if u.Scheme == "" || (u.Host == "" && u.Path == "" && u.Opaque == "") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"invalid callback URL",
			fmt.Sprintf("The value %q is not a valid URL: must include a scheme and a host, path, or opaque data", value),
		)
		return
	}
}

// buildCreateRequestFromPlan converts the Terraform plan model into an API create request.
// The optional settings are taken from the configuration, so one that is not configured is never sent and a change made to it outside Terraform is never overwritten
func buildCreateRequestFromPlan(ctx context.Context, plan, config *clientResourceModel) *client.OIDCClientCreateRequest {
	var callbackURLs []string
	_ = plan.CallbackURLs.ElementsAs(ctx, &callbackURLs, false)

	var logoutCallbackURLs []string
	if !plan.LogoutCallbackURLs.IsNull() {
		_ = plan.LogoutCallbackURLs.ElementsAs(ctx, &logoutCallbackURLs, false)
	}

	var launchPtr *string
	if !plan.LaunchURL.IsNull() && !plan.LaunchURL.IsUnknown() && plan.LaunchURL.ValueString() != "" {
		v := plan.LaunchURL.ValueString()
		launchPtr = &v
	}

	// Determine if group restriction is enabled based on allowed_user_groups
	var isGroupRestricted bool
	if !plan.AllowedUserGroups.IsNull() && !plan.AllowedUserGroups.IsUnknown() {
		var groupIDs []string
		_ = plan.AllowedUserGroups.ElementsAs(ctx, &groupIDs, false)
		isGroupRestricted = len(groupIDs) > 0
	}

	return &client.OIDCClientCreateRequest{
		Name:                                plan.Name.ValueString(),
		CallbackURLs:                        callbackURLs,
		LogoutCallbackURLs:                  logoutCallbackURLs,
		IsPublic:                            plan.IsPublic.ValueBool(),
		RequiresReauthentication:            plan.RequiresReauthentication.ValueBool(),
		RequiresPushedAuthorizationRequests: plan.RequiresPushedAuthorizationRequests.ValueBool(),
		LaunchURL:                           launchPtr,
		PkceEnabled:                         plan.PkceEnabled.ValueBool(),
		IsGroupRestricted:                   isGroupRestricted,
		Credentials:                         buildCredentialsFromPlan(ctx, plan),
		Notes:                               config.Notes.ValueStringPointer(),
		BackchannelLogoutURL:                config.BackchannelLogoutURL.ValueStringPointer(),
		SkipConsent:                         config.SkipConsent.ValueBoolPointer(),
		DeviceCodeEnabled:                   config.DeviceCodeEnabled.ValueBoolPointer(),
		TokenSigningAlg:                     config.TokenSigningAlg.ValueStringPointer(),
		AccessTokenDurationMinutes:          config.AccessTokenDurationMinutes.ValueInt64Pointer(),
		RefreshTokenDurationMinutes:         config.RefreshTokenDurationMinutes.ValueInt64Pointer(),
		ClaimMappingPolicyID:                config.ClaimMappingPolicyID.ValueStringPointer(),
		Disabled:                            config.Disabled.ValueBoolPointer(),
	}
}

// resolveClientSettings fills in the optional settings that are only known after apply with the values Pocket ID reports
// A planned value is kept even when Pocket ID reports another one, which happens when a setting that is not configured was changed outside Terraform after the plan was made
func resolveClientSettings(plan *clientResourceModel, api *client.OIDCClient) {
	reported := *plan
	setClientSettings(&reported, api)
	plan.Notes = plannedOr(plan.Notes, reported.Notes)
	plan.BackchannelLogoutURL = plannedOr(plan.BackchannelLogoutURL, reported.BackchannelLogoutURL)
	plan.SkipConsent = plannedOr(plan.SkipConsent, reported.SkipConsent)
	plan.DeviceCodeEnabled = plannedOr(plan.DeviceCodeEnabled, reported.DeviceCodeEnabled)
	plan.TokenSigningAlg = plannedOr(plan.TokenSigningAlg, reported.TokenSigningAlg)
	plan.AccessTokenDurationMinutes = plannedOr(plan.AccessTokenDurationMinutes, reported.AccessTokenDurationMinutes)
	plan.RefreshTokenDurationMinutes = plannedOr(plan.RefreshTokenDurationMinutes, reported.RefreshTokenDurationMinutes)
	plan.ClaimMappingPolicyID = plannedOr(plan.ClaimMappingPolicyID, reported.ClaimMappingPolicyID)
	plan.Disabled = plannedOr(plan.Disabled, reported.Disabled)
}

func plannedOr[T attr.Value](planned, reported T) T {
	if planned.IsUnknown() {
		return reported
	}
	return planned
}

// setClientSettings copies the optional settings Pocket ID reports for a client into the model
func setClientSettings(model *clientResourceModel, api *client.OIDCClient) {
	model.Notes = types.StringValue(api.Notes)
	model.BackchannelLogoutURL = types.StringValue(api.BackchannelLogoutURL)
	model.SkipConsent = types.BoolValue(api.SkipConsent)
	model.DeviceCodeEnabled = types.BoolValue(api.DeviceCodeEnabled)
	model.TokenSigningAlg = types.StringValue(api.TokenSigningAlg)
	model.AccessTokenDurationMinutes = types.Int64Value(api.AccessTokenDurationMinutes)
	model.RefreshTokenDurationMinutes = types.Int64Value(api.RefreshTokenDurationMinutes)
	model.ClaimMappingPolicyID = types.StringValue(api.ClaimMappingPolicyID)
	model.Disabled = types.BoolValue(api.Disabled)
}

// buildCredentialsFromPlan converts the federated_identities plan list into API credentials.
func buildCredentialsFromPlan(ctx context.Context, plan *clientResourceModel) client.OIDCClientCredentials {
	if plan.FederatedIdentities.IsNull() || plan.FederatedIdentities.IsUnknown() {
		return client.OIDCClientCredentials{}
	}

	var identities []clientFederatedIdentityModel
	_ = plan.FederatedIdentities.ElementsAs(ctx, &identities, false)

	if len(identities) == 0 {
		return client.OIDCClientCredentials{}
	}

	federated := make([]client.OIDCClientFederatedIdentity, 0, len(identities))
	for _, identity := range identities {
		var keys []jsontypes.Normalized
		_ = identity.PublicKeys.ElementsAs(ctx, &keys, false)
		publicKeys := make([]json.RawMessage, len(keys))
		for i, key := range keys {
			publicKeys[i] = json.RawMessage(key.ValueString())
		}

		federated = append(federated, client.OIDCClientFederatedIdentity{
			Issuer:           identity.Issuer.ValueString(),
			Subject:          identity.Subject.ValueString(),
			Audience:         identity.Audience.ValueString(),
			JWKS:             identity.JWKS.ValueString(),
			PublicKeys:       publicKeys,
			ReplayProtection: identity.ReplayProtection.ValueBool(),
		})
	}

	return client.OIDCClientCredentials{FederatedIdentities: federated}
}

// federatedIdentitiesToList converts API federated identities into a Terraform list value.
func federatedIdentitiesToList(ctx context.Context, identities []client.OIDCClientFederatedIdentity) types.List {
	objType := types.ObjectType{AttrTypes: federatedIdentityAttrTypes}
	if len(identities) == 0 {
		return types.ListNull(objType)
	}

	models := make([]clientFederatedIdentityModel, 0, len(identities))
	for _, identity := range identities {
		publicKeys := types.ListNull(jsontypes.NormalizedType{})
		if len(identity.PublicKeys) > 0 {
			keys := make([]jsontypes.Normalized, len(identity.PublicKeys))
			for i, key := range identity.PublicKeys {
				keys[i] = jsontypes.NewNormalizedValue(string(key))
			}
			publicKeys, _ = types.ListValueFrom(ctx, jsontypes.NormalizedType{}, keys)
		}

		models = append(models, clientFederatedIdentityModel{
			Issuer:           types.StringValue(identity.Issuer),
			Subject:          optionalString(identity.Subject),
			Audience:         optionalString(identity.Audience),
			JWKS:             optionalString(identity.JWKS),
			PublicKeys:       publicKeys,
			ReplayProtection: types.BoolValue(identity.ReplayProtection),
		})
	}

	list, _ := types.ListValueFrom(ctx, objType, models)
	return list
}

// optionalString returns a null string value when the input is empty.
func optionalString(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

// mapAPIClientToModel maps an API OIDCClient response into the Terraform resource model.
func mapAPIClientToModel(ctx context.Context, api *client.OIDCClient) clientResourceModel {
	var model clientResourceModel
	model.ID = types.StringValue(api.ID)
	model.Name = types.StringValue(api.Name)
	model.IsPublic = types.BoolValue(api.IsPublic)
	model.PkceEnabled = types.BoolValue(api.PkceEnabled)
	model.HasLogo = types.BoolValue(api.HasLogo)
	model.HasDarkLogo = types.BoolValue(api.HasDarkLogo)
	model.RequiresReauthentication = types.BoolValue(api.RequiresReauthentication)
	model.FederatedIdentities = federatedIdentitiesToList(ctx, api.Credentials.FederatedIdentities)

	callbackURLs, _ := types.ListValueFrom(ctx, types.StringType, api.CallbackURLs)
	model.CallbackURLs = callbackURLs

	if len(api.LogoutCallbackURLs) > 0 {
		logoutURLs, _ := types.ListValueFrom(ctx, types.StringType, api.LogoutCallbackURLs)
		model.LogoutCallbackURLs = logoutURLs
	} else {
		model.LogoutCallbackURLs = types.ListNull(types.StringType)
	}

	if len(api.AllowedUserGroups) > 0 {
		var groupIDs []string
		for _, g := range api.AllowedUserGroups {
			groupIDs = append(groupIDs, g.ID)
		}
		allowed, _ := types.SetValueFrom(ctx, types.StringType, groupIDs)
		model.AllowedUserGroups = allowed
	} else {
		model.AllowedUserGroups = types.SetNull(types.StringType)
	}

	if api.LaunchURL != "" {
		model.LaunchURL = types.StringValue(api.LaunchURL)
	} else {
		model.LaunchURL = types.StringNull()
	}

	return model
}

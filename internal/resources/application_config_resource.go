package resources

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

// applicationConfigID is the fixed identifier used for the singleton
// application configuration resource.
const applicationConfigID = "application-configuration"

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = &applicationConfigResource{}
	_ resource.ResourceWithConfigure   = &applicationConfigResource{}
	_ resource.ResourceWithImportState = &applicationConfigResource{}
	_ resource.ResourceWithModifyPlan  = &applicationConfigResource{}
)

// NewApplicationConfigResource is a helper function to simplify the provider implementation.
func NewApplicationConfigResource() resource.Resource {
	return &applicationConfigResource{}
}

// applicationConfigResource is the resource implementation.
type applicationConfigResource struct {
	client *client.Client
}

// applicationConfigModel maps the application configuration schema data
type applicationConfigModel struct {
	ID types.String `tfsdk:"id"`

	// General
	AppName                   types.String `tfsdk:"app_name"`
	SessionDuration           types.String `tfsdk:"session_duration"`
	HomePageURL               types.String `tfsdk:"home_page_url"`
	EmailsVerified            types.String `tfsdk:"emails_verified"`
	AllowOwnAccountEdit       types.String `tfsdk:"allow_own_account_edit"`
	AllowUserSignups          types.String `tfsdk:"allow_user_signups"`
	SignupDefaultUserGroupIDs types.String `tfsdk:"signup_default_user_group_ids"`
	SignupDefaultCustomClaims types.String `tfsdk:"signup_default_custom_claims"`
	RequireUserEmail          types.String `tfsdk:"require_user_email"`

	// Email / SMTP
	SmtpEnabled           types.String `tfsdk:"smtp_enabled"`
	SmtpHost              types.String `tfsdk:"smtp_host"`
	SmtpPort              types.String `tfsdk:"smtp_port"`
	SmtpFrom              types.String `tfsdk:"smtp_from"`
	SmtpUser              types.String `tfsdk:"smtp_user"`
	SmtpPassword          types.String `tfsdk:"smtp_password"`
	SmtpPasswordWO        types.String `tfsdk:"smtp_password_wo"`
	SmtpPasswordWOVersion types.Int64  `tfsdk:"smtp_password_wo_version"`
	SmtpTls               types.String `tfsdk:"smtp_tls"`
	SmtpSkipCertVerify    types.String `tfsdk:"smtp_skip_cert_verify"`
	EmailVerification     types.String `tfsdk:"email_verification"`

	// LDAP
	LdapEnabled                        types.String `tfsdk:"ldap_enabled"`
	LdapUrl                            types.String `tfsdk:"ldap_url"`
	LdapBindDn                         types.String `tfsdk:"ldap_bind_dn"`
	LdapBindPassword                   types.String `tfsdk:"ldap_bind_password"`
	LdapBindPasswordWO                 types.String `tfsdk:"ldap_bind_password_wo"`
	LdapBindPasswordWOVersion          types.Int64  `tfsdk:"ldap_bind_password_wo_version"`
	LdapBase                           types.String `tfsdk:"ldap_base"`
	LdapUserSearchFilter               types.String `tfsdk:"ldap_user_search_filter"`
	LdapUserGroupSearchFilter          types.String `tfsdk:"ldap_user_group_search_filter"`
	LdapSkipCertVerify                 types.String `tfsdk:"ldap_skip_cert_verify"`
	LdapAttributeUserUniqueIdentifier  types.String `tfsdk:"ldap_attribute_user_unique_identifier"`
	LdapAttributeUserUsername          types.String `tfsdk:"ldap_attribute_user_username"`
	LdapAttributeUserEmail             types.String `tfsdk:"ldap_attribute_user_email"`
	LdapAttributeUserFirstName         types.String `tfsdk:"ldap_attribute_user_first_name"`
	LdapAttributeUserLastName          types.String `tfsdk:"ldap_attribute_user_last_name"`
	LdapAttributeUserDisplayName       types.String `tfsdk:"ldap_attribute_user_display_name"`
	LdapAttributeUserProfilePicture    types.String `tfsdk:"ldap_attribute_user_profile_picture"`
	LdapAttributeUserLanguage          types.String `tfsdk:"ldap_attribute_user_language"`
	LdapAttributeGroupMember           types.String `tfsdk:"ldap_attribute_group_member"`
	LdapAttributeGroupUniqueIdentifier types.String `tfsdk:"ldap_attribute_group_unique_identifier"`
	LdapAttributeGroupName             types.String `tfsdk:"ldap_attribute_group_name"`
	LdapAdminGroupName                 types.String `tfsdk:"ldap_admin_group_name"`
	LdapSoftDeleteUsers                types.String `tfsdk:"ldap_soft_delete_users"`
	LdapAllowProfilePictureOverride    types.String `tfsdk:"ldap_allow_profile_picture_override"`

	Appearance                      types.String `tfsdk:"appearance"`
	EmailLoginCodes                 types.String `tfsdk:"email_login_codes"`
	EmailLoginCodesForAdmins        types.String `tfsdk:"email_login_codes_for_admins"`
	DeviceLoginEnabled              types.String `tfsdk:"device_login_enabled"`
	WebauthnUserVerification        types.String `tfsdk:"webauthn_user_verification"`
	WebauthnAllowSyncedPasskeys     types.String `tfsdk:"webauthn_allow_synced_passkeys"`
	WebauthnAuthenticatorAttachment types.String `tfsdk:"webauthn_authenticator_attachment"`
	WebauthnAttestation             types.String `tfsdk:"webauthn_attestation"`
	CIMDURLAllowlist                types.String `tfsdk:"cimd_url_allowlist"`
	AutoCreateClientSecret          types.String `tfsdk:"auto_create_client_secret"`

	// Images
	Logo                  types.Object `tfsdk:"logo"`
	DarkLogo              types.Object `tfsdk:"dark_logo"`
	EmailLogo             types.Object `tfsdk:"email_logo"`
	BackgroundImage       types.Object `tfsdk:"background_image"`
	Favicon               types.Object `tfsdk:"favicon"`
	DefaultProfilePicture types.Object `tfsdk:"default_profile_picture"`
}

// fields maps each Pocket ID configuration key to the attribute that holds it
func (m *applicationConfigModel) fields() map[string]*types.String {
	return map[string]*types.String{
		"appName":                   &m.AppName,
		"sessionDuration":           &m.SessionDuration,
		"homePageUrl":               &m.HomePageURL,
		"emailsVerified":            &m.EmailsVerified,
		"allowOwnAccountEdit":       &m.AllowOwnAccountEdit,
		"allowUserSignups":          &m.AllowUserSignups,
		"signupDefaultUserGroupIDs": &m.SignupDefaultUserGroupIDs,
		"signupDefaultCustomClaims": &m.SignupDefaultCustomClaims,
		"requireUserEmail":          &m.RequireUserEmail,

		"smtpEnabled":        &m.SmtpEnabled,
		"smtpHost":           &m.SmtpHost,
		"smtpPort":           &m.SmtpPort,
		"smtpFrom":           &m.SmtpFrom,
		"smtpUser":           &m.SmtpUser,
		"smtpPassword":       &m.SmtpPassword,
		"smtpTls":            &m.SmtpTls,
		"smtpSkipCertVerify": &m.SmtpSkipCertVerify,
		"emailVerification":  &m.EmailVerification,

		"ldapEnabled":                        &m.LdapEnabled,
		"ldapUrl":                            &m.LdapUrl,
		"ldapBindDn":                         &m.LdapBindDn,
		"ldapBindPassword":                   &m.LdapBindPassword,
		"ldapBase":                           &m.LdapBase,
		"ldapUserSearchFilter":               &m.LdapUserSearchFilter,
		"ldapUserGroupSearchFilter":          &m.LdapUserGroupSearchFilter,
		"ldapSkipCertVerify":                 &m.LdapSkipCertVerify,
		"ldapAttributeUserUniqueIdentifier":  &m.LdapAttributeUserUniqueIdentifier,
		"ldapAttributeUserUsername":          &m.LdapAttributeUserUsername,
		"ldapAttributeUserEmail":             &m.LdapAttributeUserEmail,
		"ldapAttributeUserFirstName":         &m.LdapAttributeUserFirstName,
		"ldapAttributeUserLastName":          &m.LdapAttributeUserLastName,
		"ldapAttributeUserDisplayName":       &m.LdapAttributeUserDisplayName,
		"ldapAttributeUserProfilePicture":    &m.LdapAttributeUserProfilePicture,
		"ldapAttributeUserLanguage":          &m.LdapAttributeUserLanguage,
		"ldapAttributeGroupMember":           &m.LdapAttributeGroupMember,
		"ldapAttributeGroupUniqueIdentifier": &m.LdapAttributeGroupUniqueIdentifier,
		"ldapAttributeGroupName":             &m.LdapAttributeGroupName,
		"ldapAdminGroupName":                 &m.LdapAdminGroupName,
		"ldapSoftDeleteUsers":                &m.LdapSoftDeleteUsers,
		"ldapAllowProfilePictureOverride":    &m.LdapAllowProfilePictureOverride,

		"appearance":                      &m.Appearance,
		"emailLoginCodes":                 &m.EmailLoginCodes,
		"emailLoginCodesForAdmins":        &m.EmailLoginCodesForAdmins,
		"deviceLoginEnabled":              &m.DeviceLoginEnabled,
		"webauthnUserVerification":        &m.WebauthnUserVerification,
		"webauthnAllowSyncedPasskeys":     &m.WebauthnAllowSyncedPasskeys,
		"webauthnAuthenticatorAttachment": &m.WebauthnAuthenticatorAttachment,
		"webauthnAttestation":             &m.WebauthnAttestation,
		"cimdUrlAllowlist":                &m.CIMDURLAllowlist,
		"autoCreateClientSecret":          &m.AutoCreateClientSecret,
	}
}

// writeOnlyPasswords maps the Pocket ID configuration key of each password to its write-only value, which only the configuration holds
// They are kept out of fields, so no response is ever stored in them
func (m *applicationConfigModel) writeOnlyPasswords() map[string]types.String {
	return map[string]types.String{
		"smtpPassword":     m.SmtpPasswordWO,
		"ldapBindPassword": m.LdapBindPasswordWO,
	}
}

// redactedPassword is what Pocket ID returns instead of a password that is set
const redactedPassword = "XXXXXXXXXX"

// applicationConfigToModel stores the configuration Pocket ID returned in the model
// A redacted password keeps the value the model already holds, so a configured password doesn't show a diff on every plan
func applicationConfigToModel(values map[string]string, m *applicationConfigModel) {
	m.ID = types.StringValue(applicationConfigID)
	for key, field := range m.fields() {
		if values[key] == redactedPassword && !field.IsNull() && !field.IsUnknown() {
			continue
		}
		*field = types.StringValue(values[key])
	}
}

// applicationConfigPatch returns the configured values, so the settings left out of the configuration keep their current value
// A write-only password is part of every update, because Pocket ID needs it again when the server it belongs to changes
func applicationConfigPatch(plan, config *applicationConfigModel) map[string]string {
	patch := map[string]string{}
	for key, field := range plan.fields() {
		if !field.IsNull() && !field.IsUnknown() {
			patch[key] = field.ValueString()
		}
	}

	// Replace the placeholder that is planned for a write-only password with its value
	for key, password := range config.writeOnlyPasswords() {
		if !password.IsNull() {
			patch[key] = password.ValueString()
		}
	}
	return patch
}

func optionalComputedString(description string, sensitive bool) schema.StringAttribute {
	return schema.StringAttribute{
		Description: description,
		Optional:    true,
		Computed:    true,
		Sensitive:   sensitive,
	}
}

func writeOnlyPasswordAttribute(description, password string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: fmt.Sprintf("Write-only %[1]s. The value is sent to Pocket ID but never stored in the plan or state. Requires Terraform 1.11 or later. Change %[2]s_wo_version to send a new value, which is otherwise only sent along with the next change of this resource. Removing it keeps the password in Pocket ID, which setting %[2]s to an empty string clears. Conflicts with %[2]s.", description, password),
		Optional:    true,
		Sensitive:   true,
		WriteOnly:   true,
		// Pocket ID returns an empty password as is, which wouldn't match the planned placeholder
		Validators: append(writeOnlyValidators(password), stringvalidator.LengthAtLeast(1)),
	}
}

func applicationImageAttribute(description string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Description: description,
		Optional:    true,
		Attributes: map[string]schema.Attribute{
			"source": schema.StringAttribute{
				Description: "Path to the image file.",
				Required:    true,
			},
			"sha256": schema.StringAttribute{
				Description:   "SHA-256 of the image file, computed at plan time.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{sourceFileSHA256PlanModifier{}},
			},
		},
	}
}

// Metadata returns the resource type name.
func (r *applicationConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_application_config"
}

// Schema defines the schema for the resource.
func (r *applicationConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Manages the global application configuration of a Pocket ID instance.",
		MarkdownDescription: "Manages the global application configuration of a Pocket ID instance. This is a singleton resource: only one should exist per instance. Any attribute left unset inherits the current server-side value, and removing the resource from configuration leaves the live configuration untouched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Fixed identifier of the application configuration singleton.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"app_name":                      optionalComputedString("The name of the application.", false),
			"session_duration":              optionalComputedString("Session duration in minutes.", false),
			"home_page_url":                 optionalComputedString("URL of the application home page.", false),
			"emails_verified":               optionalComputedString("Whether user emails are considered verified (\"true\" or \"false\").", false),
			"allow_own_account_edit":        optionalComputedString("Whether users can edit their own account (\"true\" or \"false\").", false),
			"allow_user_signups":            optionalComputedString("User signup mode: \"disabled\", \"withToken\", or \"open\".", false),
			"signup_default_user_group_ids": optionalComputedString("JSON array of user group IDs assigned to users created via signup.", false),
			"signup_default_custom_claims":  optionalComputedString("JSON object of custom claims assigned to users created via signup.", false),
			"require_user_email":            optionalComputedString("Whether a user email is required (\"true\" or \"false\").", false),

			"smtp_enabled":             optionalComputedString("Whether Pocket ID sends emails (\"true\" or \"false\"). Needs the SMTP host and sender to be set.", false),
			"smtp_host":                optionalComputedString("SMTP server host.", false),
			"smtp_port":                optionalComputedString("SMTP server port.", false),
			"smtp_from":                optionalComputedString("Email address used as the sender.", false),
			"smtp_user":                optionalComputedString("SMTP authentication user.", false),
			"smtp_password":            optionalComputedString("SMTP authentication password.", true),
			"smtp_password_wo":         writeOnlyPasswordAttribute("SMTP authentication password", "smtp_password"),
			"smtp_password_wo_version": writeOnlyVersionAttribute("smtp_password"),
			"smtp_tls":                 optionalComputedString("SMTP TLS mode: \"none\", \"starttls\", or \"tls\".", false),
			"smtp_skip_cert_verify":    optionalComputedString("Whether to skip SMTP certificate verification (\"true\" or \"false\").", false),

			"email_verification": optionalComputedString("Email verification mode: \"disabled\", \"optional\", or \"required\". \"required\" needs require_user_email = \"true\", emails_verified = \"false\", and smtp_enabled = \"true\".", false),

			"ldap_enabled":                           optionalComputedString("Whether LDAP integration is enabled (\"true\" or \"false\").", false),
			"ldap_url":                               optionalComputedString("LDAP server URL.", false),
			"ldap_bind_dn":                           optionalComputedString("LDAP bind DN.", false),
			"ldap_bind_password":                     optionalComputedString("LDAP bind password.", true),
			"ldap_bind_password_wo":                  writeOnlyPasswordAttribute("LDAP bind password", "ldap_bind_password"),
			"ldap_bind_password_wo_version":          writeOnlyVersionAttribute("ldap_bind_password"),
			"ldap_base":                              optionalComputedString("LDAP search base.", false),
			"ldap_user_search_filter":                optionalComputedString("LDAP user search filter.", false),
			"ldap_user_group_search_filter":          optionalComputedString("LDAP user group search filter.", false),
			"ldap_skip_cert_verify":                  optionalComputedString("Whether to skip LDAP certificate verification (\"true\" or \"false\").", false),
			"ldap_attribute_user_unique_identifier":  optionalComputedString("LDAP attribute for the user unique identifier.", false),
			"ldap_attribute_user_username":           optionalComputedString("LDAP attribute for the username.", false),
			"ldap_attribute_user_email":              optionalComputedString("LDAP attribute for the user email.", false),
			"ldap_attribute_user_first_name":         optionalComputedString("LDAP attribute for the user first name.", false),
			"ldap_attribute_user_last_name":          optionalComputedString("LDAP attribute for the user last name.", false),
			"ldap_attribute_user_display_name":       optionalComputedString("LDAP attribute for the user display name.", false),
			"ldap_attribute_user_profile_picture":    optionalComputedString("LDAP attribute for the user profile picture.", false),
			"ldap_attribute_user_language":           optionalComputedString("LDAP attribute for the user language.", false),
			"ldap_attribute_group_member":            optionalComputedString("LDAP attribute for group membership.", false),
			"ldap_attribute_group_unique_identifier": optionalComputedString("LDAP attribute for the group unique identifier.", false),
			"ldap_attribute_group_name":              optionalComputedString("LDAP attribute for the group name.", false),
			"ldap_admin_group_name":                  optionalComputedString("LDAP group name granting admin privileges.", false),
			"ldap_soft_delete_users":                 optionalComputedString("Whether to soft-delete users removed from LDAP (\"true\" or \"false\").", false),
			"ldap_allow_profile_picture_override":    optionalComputedString("Whether LDAP users can change the profile picture synced from LDAP (\"true\" or \"false\").", false),

			"appearance":                        optionalComputedString("JSON object with the look of Pocket ID, such as its layout, colors, title font, text size and corner radius. Pocket ID uses its defaults for the fields left out.", false),
			"email_login_codes":                 optionalComputedString("Whether users can sign in with a code sent by email: \"disabled\", \"enabled\", or \"optIn\", which leaves it off until each user turns it on.", false),
			"email_login_codes_for_admins":      optionalComputedString("Whether admins can also sign in with a code sent by email (\"true\" or \"false\").", false),
			"device_login_enabled":              optionalComputedString("Whether users can approve a sign-in with the passkey on another device by scanning a QR code or entering a code (\"true\" or \"false\").", false),
			"webauthn_user_verification":        optionalComputedString("Whether a fingerprint, face or PIN is needed to use a passkey: \"required\" or \"preferred\".", false),
			"webauthn_allow_synced_passkeys":    optionalComputedString("Whether users can add passkeys that sync between devices, like iCloud Keychain or Google Password Manager (\"true\" or \"false\"). Synced passkeys can't be added while webauthn_attestation isn't \"none\".", false),
			"webauthn_authenticator_attachment": optionalComputedString("Which authenticators users can register passkeys on: \"any\", \"platform\" for the device itself, or \"cross-platform\" for security keys and phones.", false),
			"webauthn_attestation":              optionalComputedString("Which authenticators new passkeys must prove to be on: \"none\" for any, \"verified\" for the ones the FIDO Alliance lists, or \"l1\", \"l2\" or \"l3\" for the ones certified at least at that FIDO level.", false),
			"cimd_url_allowlist":                optionalComputedString("JSON array of URL patterns of the client metadata documents that clients can register with. An empty array turns off Client ID Metadata Documents.", false),
			"auto_create_client_secret":         optionalComputedString("Whether Pocket ID creates a secret for a new confidential client (\"true\" or \"false\").", false),

			"logo":                    applicationImageAttribute("The application logo."),
			"dark_logo":               applicationImageAttribute("The application logo in dark mode."),
			"email_logo":              applicationImageAttribute("The logo used in emails."),
			"background_image":        applicationImageAttribute("The sign-in page background image."),
			"favicon":                 applicationImageAttribute("The favicon."),
			"default_profile_picture": applicationImageAttribute("The profile picture of users without their own."),
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *applicationConfigResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = c
}

// ModifyPlan plans the redacted placeholder for a password that its write-only attribute supplies
// It is also what a refresh stores, so only a password that is missing from Pocket ID or still in state as plain text shows a diff
func (r *applicationConfigResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// There is nothing to plan for a resource that is being destroyed
	if req.Plan.Raw.IsNull() {
		return
	}

	var config, plan applicationConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	fields := plan.fields()
	for key, password := range config.writeOnlyPasswords() {
		if !password.IsNull() {
			*fields[key] = types.StringValue(redactedPassword)
		}
	}

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// applyConfig sends the configured values and writes the resulting configuration back into the plan model
func (r *applicationConfigResource) applyConfig(ctx context.Context, plan, config *applicationConfigModel, diags *diag.Diagnostics) {
	tflog.Debug(ctx, "Updating application configuration")

	updated, err := r.client.UpdateApplicationConfig(ctx, applicationConfigPatch(plan, config))
	if err != nil {
		diags.AddError(
			"Error updating application configuration",
			"Could not update application configuration: "+err.Error(),
		)
		return
	}

	applicationConfigToModel(updated, plan)
}

// Create creates the resource and sets the initial Terraform state.
func (r *applicationConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan applicationConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Write-only values are only available in the configuration
	var config applicationConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyConfig(ctx, &plan, &config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Upload the configured images
	none := types.ObjectNull(sourceFileAttrTypes)
	r.applyApplicationImages(ctx, &plan, applicationConfigModel{
		Logo: none, DarkLogo: none, EmailLogo: none, BackgroundImage: none, Favicon: none, DefaultProfilePicture: none,
	}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *applicationConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state applicationConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading application configuration")

	cfg, err := r.client.GetApplicationConfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading application configuration",
			"Could not read application configuration: "+err.Error(),
		)
		return
	}

	applicationConfigToModel(cfg, &state)

	r.refreshApplicationImages(ctx, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *applicationConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan applicationConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state applicationConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Write-only values are only available in the configuration
	var config applicationConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyConfig(ctx, &plan, &config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Upload, replace or reset images
	r.applyApplicationImages(ctx, &plan, state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// applyApplicationImages makes the server's images match the plan and writes
// the values to store in state back into the plan model.
func (r *applicationConfigResource) applyApplicationImages(ctx context.Context, plan *applicationConfigModel, prior applicationConfigModel, diags *diag.Diagnostics) {
	var d diag.Diagnostics
	plan.Logo, d = r.applyApplicationImage(ctx, client.ApplicationImageLogo, "logo", true, plan.Logo, prior.Logo)
	diags.Append(d...)
	plan.DarkLogo, d = r.applyApplicationImage(ctx, client.ApplicationImageDarkLogo, "dark_logo", true, plan.DarkLogo, prior.DarkLogo)
	diags.Append(d...)
	plan.EmailLogo, d = r.applyApplicationImage(ctx, client.ApplicationImageEmailLogo, "email_logo", false, plan.EmailLogo, prior.EmailLogo)
	diags.Append(d...)
	plan.BackgroundImage, d = r.applyApplicationImage(ctx, client.ApplicationImageBackground, "background_image", true, plan.BackgroundImage, prior.BackgroundImage)
	diags.Append(d...)
	plan.Favicon, d = r.applyApplicationImage(ctx, client.ApplicationImageFavicon, "favicon", false, plan.Favicon, prior.Favicon)
	diags.Append(d...)
	plan.DefaultProfilePicture, d = r.applyApplicationImage(ctx, client.ApplicationImageDefaultProfilePicture, "default_profile_picture", true, plan.DefaultProfilePicture, prior.DefaultProfilePicture)
	diags.Append(d...)
}

// refreshApplicationImages drops managed images that are gone from the server
// (deleted in the UI) from state, so the next plan uploads them again.
func (r *applicationConfigResource) refreshApplicationImages(ctx context.Context, state *applicationConfigModel, diags *diag.Diagnostics) {
	state.Logo = r.refreshApplicationImage(ctx, client.ApplicationImageLogo, state.Logo, diags)
	state.DarkLogo = r.refreshApplicationImage(ctx, client.ApplicationImageDarkLogo, state.DarkLogo, diags)
	state.EmailLogo = r.refreshApplicationImage(ctx, client.ApplicationImageEmailLogo, state.EmailLogo, diags)
	state.BackgroundImage = r.refreshApplicationImage(ctx, client.ApplicationImageBackground, state.BackgroundImage, diags)
	state.Favicon = r.refreshApplicationImage(ctx, client.ApplicationImageFavicon, state.Favicon, diags)
	state.DefaultProfilePicture = r.refreshApplicationImage(ctx, client.ApplicationImageDefaultProfilePicture, state.DefaultProfilePicture, diags)
}

// refreshApplicationImage returns the managed image value to keep in state:
// null when Pocket ID no longer has a custom version of it.
func (r *applicationConfigResource) refreshApplicationImage(ctx context.Context, image client.ApplicationImage, managed types.Object, diags *diag.Diagnostics) types.Object {
	if managed.IsNull() {
		return managed
	}
	set, err := r.client.ApplicationImageSet(ctx, image)
	if err != nil {
		diags.AddError("Error reading application image", "Could not read application image: "+err.Error())
		return managed
	}
	if !set {
		return types.ObjectNull(sourceFileAttrTypes)
	}
	return managed
}

// applyApplicationImage uploads, resets or stops managing one image, and
// returns the value to store in state. Pocket ID can only reset an image that
// is deletable; the others stay on the server when removed from the
// configuration.
func (r *applicationConfigResource) applyApplicationImage(ctx context.Context, image client.ApplicationImage, attribute string, deletable bool, planned, prior types.Object) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	if planned.Equal(prior) {
		return planned, diags
	}

	if planned.IsNull() {
		if !deletable {
			diags.AddAttributeWarning(path.Root(attribute), "Image not removed from Pocket ID",
				fmt.Sprintf("Pocket ID cannot remove the %s. It is no longer managed by Terraform and stays until replaced.", attribute))
			return planned, diags
		}
		if err := r.client.DeleteApplicationImage(ctx, image); err != nil {
			diags.AddAttributeError(path.Root(attribute), "Error resetting application image", err.Error())
		}
		return planned, diags
	}

	var file sourceFileModel
	diags.Append(planned.As(ctx, &file, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return planned, diags
	}

	sourcePath := path.Root(attribute).AtName("source")
	data, sum, err := readSourceFile(file.Source.ValueString())
	if err != nil {
		diags.AddAttributeError(sourcePath, "Error setting application image", err.Error())
		return planned, diags
	}

	filename := filepath.Base(file.Source.ValueString())
	if err := r.client.UpdateApplicationImage(ctx, image, filename, data); err != nil {
		diags.AddAttributeError(sourcePath, "Error setting application image",
			fmt.Sprintf("Pocket ID rejected %q: %s", filename, err))
		return planned, diags
	}

	file.SHA256 = types.StringValue(sum)
	obj, d := types.ObjectValueFrom(ctx, sourceFileAttrTypes, file)
	diags.Append(d...)
	return obj, diags
}

// Delete removes the resource from state. The application configuration is a
// singleton that always exists, so the live configuration is left untouched.
func (r *applicationConfigResource) Delete(ctx context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
	tflog.Info(ctx, "Removing application configuration from state; the live Pocket ID configuration is left unchanged")
}

// ImportState imports the singleton application configuration into Terraform.
func (r *applicationConfigResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

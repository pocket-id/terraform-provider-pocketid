package resources

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ resource.Resource                = &claimMappingPolicyResource{}
	_ resource.ResourceWithConfigure   = &claimMappingPolicyResource{}
	_ resource.ResourceWithImportState = &claimMappingPolicyResource{}
)

func NewClaimMappingPolicyResource() resource.Resource {
	return &claimMappingPolicyResource{}
}

type claimMappingPolicyResource struct {
	client *client.Client
}

type claimMappingPolicyResourceModel struct {
	ID            types.String                 `tfsdk:"id"`
	Name          types.String                 `tfsdk:"name"`
	IsDefault     types.Bool                   `tfsdk:"is_default"`
	ClaimMappings map[string]claimMappingModel `tfsdk:"claim_mappings"`
}

// claimMappingModel maps a claim of the policy, which the claim_mappings attribute holds by name
type claimMappingModel struct {
	SourceType  types.String `tfsdk:"source_type"`
	SourceValue types.String `tfsdk:"source_value"`
	Scopes      []string     `tfsdk:"scopes"`
	AccessToken types.Bool   `tfsdk:"access_token"`
	IDToken     types.Bool   `tfsdk:"id_token"`
	UserInfo    types.Bool   `tfsdk:"user_info"`
}

func (r *claimMappingPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_claim_mapping_policy"
}

func (r *claimMappingPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a claim mapping policy in Pocket ID.",
		MarkdownDescription: "Manages a claim mapping policy in Pocket ID, which decides which claims clients receive in their tokens and from the userinfo endpoint. " +
			"Set `claim_mapping_policy_id` of a `pocketid_client` to put the client on the policy. Clients without a policy of their own follow the default policy.\n\n" +
			"-> A policy replaces the built-in one instead of adding to it, so clients on the policy only receive the claims it lists. " +
			"The built-in policy itself can't be managed with this resource. Use the `pocketid_claim_mapping_policy` data source to read it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the claim mapping policy.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The display name of the policy.",
				Required:    true,
			},
			"is_default": schema.BoolAttribute{
				Description: "Whether clients without a policy of their own follow this policy. Only one policy can be the default, so set it on a single policy. When no policy sets it, the built-in policy is the default. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"claim_mappings": schema.MapNestedAttribute{
				Description: "The claims that clients on the policy receive, by the name of the claim. Claims that Pocket ID sets itself, such as sub, can't be mapped. An empty map releases no claims.",
				Required:    true,
				Validators: []validator.Map{
					mapvalidator.NoNullValues(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"source_type": schema.StringAttribute{
							Description: "Where the value of the claim comes from, which is user_field, custom_claim or static.",
							Required:    true,
							Validators: []validator.String{
								stringvalidator.OneOf("user_field", "custom_claim", "static"),
							},
						},
						"source_value": schema.StringAttribute{
							Description: "The source of the value, depending on source_type. " +
								"For user_field, one of id, email, email_verified, first_name, last_name, full_name, display_name, username, locale, picture, groups or client_groups, where client_groups only holds the groups the client allows. " +
								"For custom_claim, the key of a custom claim, or * in a claim that is also named * to release every custom claim under its own name. " +
								"For static, the value every user gets, where valid JSON such as true or [\"a\"] is released as that JSON value instead of as a string.",
							Required: true,
						},
						"scopes": schema.SetAttribute{
							Description: "The scopes that release the claim, where the client has to request at least one of them. Each is openid, profile, email, groups, client_groups, offline_access or the key of a custom scope.",
							Required:    true,
							ElementType: types.StringType,
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
								setvalidator.NoNullValues(),
							},
						},
						"access_token": schema.BoolAttribute{
							Description: "Whether the access token carries the claim. Each claim needs at least one of access_token, id_token and user_info. Defaults to false.",
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
						},
						"id_token": schema.BoolAttribute{
							Description: "Whether the ID token carries the claim. Defaults to false.",
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
						},
						"user_info": schema.BoolAttribute{
							Description: "Whether the userinfo endpoint returns the claim. Defaults to false.",
							Optional:    true,
							Computed:    true,
							Default:     booldefault.StaticBool(false),
						},
					},
				},
			},
		},
	}
}

func (r *claimMappingPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *claimMappingPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan claimMappingPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.CreateClaimMappingPolicy(ctx, plan.toRequest())
	if err != nil {
		resp.Diagnostics.AddError("Error creating claim mapping policy", "Could not create claim mapping policy, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newClaimMappingPolicyResourceModel(policy))...)
}

func (r *claimMappingPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state claimMappingPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A policy deleted outside Terraform leaves the state, so that Terraform creates it again
	policy, err := r.client.GetClaimMappingPolicy(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading claim mapping policy", "Could not read claim mapping policy ID "+state.ID.ValueString()+": "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newClaimMappingPolicyResourceModel(policy))...)
}

func (r *claimMappingPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan claimMappingPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.UpdateClaimMappingPolicy(ctx, plan.ID.ValueString(), plan.toRequest())
	if err != nil {
		resp.Diagnostics.AddError("Error updating claim mapping policy", "Could not update claim mapping policy, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newClaimMappingPolicyResourceModel(policy))...)
}

func (r *claimMappingPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state claimMappingPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteClaimMappingPolicy(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting claim mapping policy", "Could not delete claim mapping policy, unexpected error: "+err.Error())
	}
}

func (r *claimMappingPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (m *claimMappingPolicyResourceModel) toRequest() *client.ClaimMappingPolicyRequest {
	// Pocket ID keeps the order of the mappings, so sorting them stops the admin UI from showing them in a new order after every update
	mappings := make([]client.ClaimMapping, 0, len(m.ClaimMappings))
	for _, name := range slices.Sorted(maps.Keys(m.ClaimMappings)) {
		mapping := m.ClaimMappings[name]
		mappings = append(mappings, client.ClaimMapping{
			ClaimName:   name,
			SourceType:  mapping.SourceType.ValueString(),
			SourceValue: mapping.SourceValue.ValueString(),
			Scope:       mapping.Scopes,
			AccessToken: mapping.AccessToken.ValueBool(),
			IDToken:     mapping.IDToken.ValueBool(),
			UserInfo:    mapping.UserInfo.ValueBool(),
		})
	}

	return &client.ClaimMappingPolicyRequest{
		Name:          m.Name.ValueString(),
		IsDefault:     m.IsDefault.ValueBool(),
		ClaimMappings: mappings,
	}
}

func newClaimMappingPolicyResourceModel(policy *client.ClaimMappingPolicy) *claimMappingPolicyResourceModel {
	mappings := make(map[string]claimMappingModel, len(policy.ClaimMappings))
	for _, mapping := range policy.ClaimMappings {
		mappings[mapping.ClaimName] = claimMappingModel{
			SourceType:  types.StringValue(mapping.SourceType),
			SourceValue: types.StringValue(mapping.SourceValue),
			Scopes:      mapping.Scope,
			AccessToken: types.BoolValue(mapping.AccessToken),
			IDToken:     types.BoolValue(mapping.IDToken),
			UserInfo:    types.BoolValue(mapping.UserInfo),
		}
	}

	return &claimMappingPolicyResourceModel{
		ID:            types.StringValue(policy.ID),
		Name:          types.StringValue(policy.Name),
		IsDefault:     types.BoolValue(policy.IsDefault),
		ClaimMappings: mappings,
	}
}

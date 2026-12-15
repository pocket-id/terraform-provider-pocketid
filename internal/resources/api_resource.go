package resources

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	_ resource.Resource                = &apiResource{}
	_ resource.ResourceWithConfigure   = &apiResource{}
	_ resource.ResourceWithImportState = &apiResource{}
)

func NewAPIResource() resource.Resource {
	return &apiResource{}
}

type apiResource struct {
	client *client.Client
}

type apiResourceModel struct {
	ID                    types.String                  `tfsdk:"id"`
	Name                  types.String                  `tfsdk:"name"`
	Resource              types.String                  `tfsdk:"resource"`
	AccessTokenSigningAlg types.String                  `tfsdk:"access_token_signing_alg"`
	AllowCIMDClients      types.Bool                    `tfsdk:"allow_cimd_clients"`
	Permissions           map[string]apiPermissionModel `tfsdk:"permissions"`
}

// apiPermissionModel maps a permission of the API, which the permissions attribute holds by key
type apiPermissionModel struct {
	Name                  types.String `tfsdk:"name"`
	Description           types.String `tfsdk:"description"`
	Icon                  types.String `tfsdk:"icon"`
	AllowedForCIMDClients types.Bool   `tfsdk:"allowed_for_cimd_clients"`
}

func (r *apiResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api"
}

func (r *apiResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an API in Pocket ID.",
		MarkdownDescription: "Manages an API in Pocket ID. An API is a resource server that clients request access tokens for, and its permissions are the scopes they can request. " +
			"Use `pocketid_api_client_access` to let a client request tokens for the API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the API.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The display name of the API.",
				Required:    true,
			},
			"resource": schema.StringAttribute{
				Description: "The absolute URI that identifies the API, such as https://api.example.com. Clients send it as the resource parameter and access tokens carry it as their audience. It must not end with a slash, and changing it creates a new API.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					// Pocket ID stores the resource without trailing slashes, which the state would then differ from
					stringvalidator.RegexMatches(regexp.MustCompile(`[^/]$`), "must not end with a slash"),
				},
			},
			"access_token_signing_alg": schema.StringAttribute{
				Description: "The algorithm that signs the access tokens issued for the API, such as ES256. When not set, the algorithm of the default key is used.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"allow_cimd_clients": schema.BoolAttribute{
				Description: "Whether every client registered through a Client ID Metadata Document may request tokens for the API that act for a signed-in user, without access of its own. Such clients can only request the permissions that set allowed_for_cimd_clients. Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"permissions": schema.MapNestedAttribute{
				Description: "The permissions of the API by key, which is the scope clients request, such as orders:read. Removing a permission also removes it from every client's access.",
				Optional:    true,
				Validators: []validator.Map{
					mapvalidator.NoNullValues(),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Description: "The name shown to admins and on the consent screen.",
							Required:    true,
						},
						"description": schema.StringAttribute{
							Description: "The description shown on the consent screen.",
							Optional:    true,
						},
						"icon": schema.StringAttribute{
							Description: "The name of the Solar icon shown next to the permission, such as cart or user-id. When not set, a key icon is shown.",
							Optional:    true,
							Validators: []validator.String{
								stringvalidator.LengthAtLeast(1),
							},
						},
						"allowed_for_cimd_clients": schema.BoolAttribute{
							Description: "Whether clients registered through a Client ID Metadata Document may request the permission once allow_cimd_clients is set. Defaults to false.",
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

func (r *apiResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *apiResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the API, which Pocket ID only lets start with a name and a resource
	api, err := r.client.CreateAPI(ctx, &client.APICreateRequest{
		Name:     plan.Name.ValueString(),
		Resource: plan.Resource.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating API", "Could not create API, unexpected error: "+err.Error())
		return
	}

	// Save the API before the remaining settings are applied, so that a failure leaves a tainted resource that Terraform replaces instead of an API it doesn't know of
	plan.ID = types.StringValue(api.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err = r.apply(ctx, api.ID, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error creating API", "Could not configure the created API, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An API deleted outside Terraform leaves the state, so that Terraform creates it again
	api, err := r.client.GetAPI(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading API", "Could not read API ID "+state.ID.ValueString()+": "+err.Error())
		return
	}

	r.mapToState(&state, api)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *apiResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan apiResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.apply(ctx, plan.ID.ValueString(), &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating API", "Could not update API, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteAPI(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting API", "Could not delete API, unexpected error: "+err.Error())
	}
}

func (r *apiResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// apply sends the planned settings of an existing API, which Pocket ID takes through three endpoints, and maps the resulting API onto the plan
func (r *apiResource) apply(ctx context.Context, id string, plan *apiResourceModel) error {
	// Update the properties of the API itself, where an empty signing algorithm resets it to the default key's
	_, err := r.client.UpdateAPI(ctx, id, &client.APIUpdateRequest{
		Name:                  plan.Name.ValueString(),
		AccessTokenSigningAlg: plan.AccessTokenSigningAlg.ValueString(),
	})
	if err != nil {
		return err
	}

	// Replace the permissions, which also gives the new ones the IDs the next step refers to
	permissions := make([]client.APIPermissionInput, 0, len(plan.Permissions))
	for key, permission := range plan.Permissions {
		permissions = append(permissions, client.APIPermissionInput{
			Key:         key,
			Name:        permission.Name.ValueString(),
			Description: permission.Description.ValueStringPointer(),
			Icon:        permission.Icon.ValueString(),
		})
	}
	api, err := r.client.UpdateAPIPermissions(ctx, id, permissions)
	if err != nil {
		return err
	}

	// Replace what metadata document clients may request
	var cimdPermissionIDs []string
	for _, permission := range api.Permissions {
		if plan.Permissions[permission.Key].AllowedForCIMDClients.ValueBool() {
			cimdPermissionIDs = append(cimdPermissionIDs, permission.ID)
		}
	}
	api, err = r.client.UpdateAPICIMDAccess(ctx, id, plan.AllowCIMDClients.ValueBool(), cimdPermissionIDs)
	if err != nil {
		return err
	}

	r.mapToState(plan, api)
	return nil
}

// mapToState maps an API response onto the resource model
func (r *apiResource) mapToState(model *apiResourceModel, api *client.API) {
	model.ID = types.StringValue(api.ID)
	model.Name = types.StringValue(api.Name)
	model.Resource = types.StringValue(api.Resource)
	model.AccessTokenSigningAlg = optionalString(api.AccessTokenSigningAlg)
	model.AllowCIMDClients = types.BoolValue(api.AllowCIMDClients)

	permissions := make(map[string]apiPermissionModel, len(api.Permissions))
	for _, permission := range api.Permissions {
		permissions[permission.Key] = apiPermissionModel{
			Name:                  types.StringValue(permission.Name),
			Description:           types.StringPointerValue(permission.Description),
			Icon:                  optionalString(permission.Icon),
			AllowedForCIMDClients: types.BoolValue(permission.AllowedForCIMDClients),
		}
	}

	// An API without permissions keeps an empty map, which a for expression can produce, and otherwise leaves the attribute unset
	switch {
	case len(permissions) > 0:
		model.Permissions = permissions
	case len(model.Permissions) > 0:
		model.Permissions = nil
	}
}

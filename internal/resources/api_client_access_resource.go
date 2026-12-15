package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ resource.Resource                = &apiClientAccessResource{}
	_ resource.ResourceWithConfigure   = &apiClientAccessResource{}
	_ resource.ResourceWithImportState = &apiClientAccessResource{}
)

func NewAPIClientAccessResource() resource.Resource {
	return &apiClientAccessResource{}
}

type apiClientAccessResource struct {
	client *client.Client
}

// apiClientAccessResourceModel holds a nil permission set for no access and an empty one for access without permissions
type apiClientAccessResourceModel struct {
	APIID                    types.String `tfsdk:"api_id"`
	ClientID                 types.String `tfsdk:"client_id"`
	UserDelegatedPermissions []string     `tfsdk:"user_delegated_permissions"`
	ClientPermissions        []string     `tfsdk:"client_permissions"`
}

func (r *apiClientAccessResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_client_access"
}

func (r *apiClientAccessResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages the access of an OIDC client to an API in Pocket ID.",
		MarkdownDescription: "Manages the access of an OIDC client to an API in Pocket ID, which lets the client request access tokens for the API. " +
			"Tokens either act for a signed-in user or for the client itself, and each kind has its own set of permissions.\n\n" +
			"The resource holds all access that was granted to the client for the API, so access granted outside Terraform is removed. " +
			"What `allow_cimd_clients` of the API gives to every metadata document client is not part of it.\n\n" +
			"-> Use the API ID `00000000-0000-0000-0000-000000000000` to grant access to the API of Pocket ID itself, whose permissions are the scopes of Pocket ID. " +
			"As that grants admin access, the API key also needs the `admin-access:write` scope.",
		Attributes: map[string]schema.Attribute{
			"api_id": schema.StringAttribute{
				Description: "The ID of the API the client gets access to.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"client_id": schema.StringAttribute{
				Description: "The ID of the OIDC client that gets access.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"user_delegated_permissions": schema.SetAttribute{
				Description: "The keys of the permissions the client may request in tokens that act for a signed-in user. An empty set lets the client request such tokens without any permission. When not set, the client can't request them.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.NoNullValues(),
					// Without either kind of access there is no grant in Pocket ID that the resource could track
					setvalidator.AtLeastOneOf(path.MatchRoot("client_permissions")),
				},
			},
			"client_permissions": schema.SetAttribute{
				Description: "The keys of the permissions the client may request in tokens that act for the client itself, which it gets with the client credentials grant. An empty set lets the client request such tokens without any permission. When not set, the client can't request them, which is the only option for a public client.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.NoNullValues(),
				},
			},
		},
	}
}

func (r *apiClientAccessResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *apiClientAccessResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiClientAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.apply(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error creating API client access", "Could not grant the client access to the API: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiClientAccessResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiClientAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	grants, err := r.client.ListClientAPIGrants(ctx, state.ClientID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error reading API client access", "Could not read the API access of client ID "+state.ClientID.ValueString()+": "+err.Error())
		return
	}

	// Pocket ID also lists the APIs the client only reaches as a metadata document client, where it holds no grant of its own
	for _, grant := range grants {
		if grant.API.ID != state.APIID.ValueString() || !grant.UserDelegatedAccess && !grant.ClientAccess {
			continue
		}
		mapAPIClientGrantToState(&state, &grant.API, &grant.APIClientGrant)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	// The grant is gone, as is the case when its API or client was deleted, so Terraform has to create it again
	resp.State.RemoveResource(ctx)
}

func (r *apiClientAccessResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan apiClientAccessResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.apply(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Error updating API client access", "Could not update the access of the client to the API: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *apiClientAccessResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiClientAccessResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteAPIClientGrant(ctx, state.APIID.ValueString(), state.ClientID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting API client access", "Could not revoke the access of the client to the API: "+err.Error())
	}
}

// ImportState imports an existing resource into Terraform by the IDs of the API and the client
func (r *apiClientAccessResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// The API ID comes first, as it is a UUID while a client ID may itself contain a slash
	apiID, clientID, ok := strings.Cut(req.ID, "/")
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Expected an import ID in the format api_id/client_id, got: "+req.ID)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("api_id"), apiID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("client_id"), clientID)...)
}

// apply replaces the grant of the client on the API with the planned one and maps the grant Pocket ID stored onto the model
func (r *apiClientAccessResource) apply(ctx context.Context, model *apiClientAccessResourceModel) error {
	// Pocket ID takes the permissions by ID, so look them up by key in the API
	api, err := r.client.GetAPI(ctx, model.APIID.ValueString())
	if err != nil {
		return err
	}
	permissionIDs := func(keys []string) ([]string, error) {
		ids := make([]string, 0, len(keys))
		for _, key := range keys {
			index := slices.IndexFunc(api.Permissions, func(permission client.APIPermission) bool { return permission.Key == key })
			if index < 0 {
				return nil, fmt.Errorf("the API %q has no permission %q", api.Name, key)
			}
			ids = append(ids, api.Permissions[index].ID)
		}
		return ids, nil
	}

	// Build the grant from the planned permission sets
	grant := client.APIClientGrant{
		UserDelegatedAccess: model.UserDelegatedPermissions != nil,
		ClientAccess:        model.ClientPermissions != nil,
	}
	grant.UserDelegatedPermissionIDs, err = permissionIDs(model.UserDelegatedPermissions)
	if err != nil {
		return err
	}
	grant.ClientPermissionIDs, err = permissionIDs(model.ClientPermissions)
	if err != nil {
		return err
	}

	// Pocket ID rejects the grant as a whole when the client can't hold a part of it
	applied, err := r.client.UpdateAPIClientGrant(ctx, model.APIID.ValueString(), model.ClientID.ValueString(), &grant)
	if err != nil {
		return err
	}
	mapAPIClientGrantToState(model, api, applied)
	return nil
}

// mapAPIClientGrantToState maps a grant onto the resource model, which holds the permissions by the keys they have on the API
func mapAPIClientGrantToState(model *apiClientAccessResourceModel, api *client.API, grant *client.APIClientGrant) {
	permissionKeys := make(map[string]string, len(api.Permissions))
	for _, permission := range api.Permissions {
		permissionKeys[permission.ID] = permission.Key
	}

	// Access without permissions is an empty set, which differs from the nil set that stands for no access
	keys := func(access bool, ids []string) []string {
		if !access {
			return nil
		}
		keys := make([]string, 0, len(ids))
		for _, id := range ids {
			keys = append(keys, permissionKeys[id])
		}
		return keys
	}
	model.UserDelegatedPermissions = keys(grant.UserDelegatedAccess, grant.UserDelegatedPermissionIDs)
	model.ClientPermissions = keys(grant.ClientAccess, grant.ClientPermissionIDs)
}

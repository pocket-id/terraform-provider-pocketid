package resources

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = &customScopeResource{}
	_ resource.ResourceWithConfigure   = &customScopeResource{}
	_ resource.ResourceWithImportState = &customScopeResource{}
)

func NewCustomScopeResource() resource.Resource {
	return &customScopeResource{}
}

type customScopeResource struct {
	client *client.Client
}

type customScopeResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Key         types.String `tfsdk:"key"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Icon        types.String `tfsdk:"icon"`
}

func (r *customScopeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_scope"
}

func (r *customScopeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a custom scope in Pocket ID.",
		MarkdownDescription: "Manages a custom scope in Pocket ID, which lets clients ask for extra claims and is its own entry on the consent screen. " +
			"To release a claim with it, add the scope to the claim in a `pocketid_claim_mapping_policy`. Clients on that policy can then request the scope.\n\n" +
			"-> Pocket ID only deletes a scope that no policy uses anymore. " +
			"Set `create_before_destroy` as in the example, so that Terraform updates the policy before it deletes the scope. " +
			"It has to be applied before you remove the scope or change its key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the custom scope.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				Description: "The scope as clients request it, such as kubernetes. It can't be a built-in scope such as profile or the key of an API permission, and changing it creates a new scope.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "The name shown on the consent screen.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "The description shown on the consent screen, which tells users what the client receives.",
				Required:    true,
			},
			"icon": schema.StringAttribute{
				Description: "The name of the Solar icon shown next to the scope, such as cart or user-id. When not set, a key icon is shown.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
		},
	}
}

func (r *customScopeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *customScopeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan customScopeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scope, err := r.client.CreateCustomScope(ctx, plan.toRequest())
	if err != nil {
		resp.Diagnostics.AddError("Error creating custom scope", "Could not create custom scope, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newCustomScopeResourceModel(scope))...)
}

func (r *customScopeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state customScopeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scopes, err := r.client.ListCustomScopes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading custom scope", "Could not list the custom scopes: "+err.Error())
		return
	}

	// An import only knows the key, while afterwards the ID tells the scope apart from one that was created with the same key outside Terraform
	// A scope deleted outside Terraform leaves the state, so that Terraform creates it again
	index := slices.IndexFunc(scopes.Data, func(scope client.CustomScope) bool {
		if state.ID.IsNull() {
			return scope.Key == state.Key.ValueString()
		}
		return scope.ID == state.ID.ValueString()
	})
	if index < 0 {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newCustomScopeResourceModel(&scopes.Data[index]))...)
}

func (r *customScopeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan customScopeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	scope, err := r.client.UpdateCustomScope(ctx, plan.ID.ValueString(), plan.toRequest())
	if err != nil {
		resp.Diagnostics.AddError("Error updating custom scope", "Could not update custom scope, unexpected error: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newCustomScopeResourceModel(scope))...)
}

func (r *customScopeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state customScopeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteCustomScope(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error deleting custom scope", "Could not delete custom scope, unexpected error: "+err.Error()+"\n\nIf a claim mapping policy in this configuration used the scope, apply create_before_destroy on the scope first, so that Terraform updates the policy before it deletes the scope.")
	}
}

func (r *customScopeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("key"), req, resp)
}

func (m *customScopeResourceModel) toRequest() *client.CustomScopeRequest {
	return &client.CustomScopeRequest{
		Key:         m.Key.ValueString(),
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
		Icon:        m.Icon.ValueString(),
	}
}

func newCustomScopeResourceModel(scope *client.CustomScope) *customScopeResourceModel {
	return &customScopeResourceModel{
		ID:          types.StringValue(scope.ID),
		Key:         types.StringValue(scope.Key),
		Name:        types.StringValue(scope.Name),
		Description: types.StringValue(scope.Description),
		Icon:        optionalString(scope.Icon),
	}
}

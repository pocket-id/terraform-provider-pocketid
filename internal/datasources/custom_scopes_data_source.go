package datasources

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ datasource.DataSource              = &customScopesDataSource{}
	_ datasource.DataSourceWithConfigure = &customScopesDataSource{}
)

func NewCustomScopesDataSource() datasource.DataSource {
	return &customScopesDataSource{}
}

type customScopesDataSource struct {
	client *client.Client
}

type customScopesDataSourceModel struct {
	CustomScopes []customScopeDataSourceModel `tfsdk:"custom_scopes"`
}

type customScopeDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Key         types.String `tfsdk:"key"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Icon        types.String `tfsdk:"icon"`
	Policies    []string     `tfsdk:"policies"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (d *customScopesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_scopes"
}

func (d *customScopesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves all custom scopes from Pocket ID.",
		Attributes: map[string]schema.Attribute{
			"custom_scopes": schema.ListNestedAttribute{
				Description: "The custom scopes.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "The ID of the custom scope.",
							Computed:    true,
						},
						"key": schema.StringAttribute{
							Description: "The scope as clients request it.",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "The name shown on the consent screen.",
							Computed:    true,
						},
						"description": schema.StringAttribute{
							Description: "The description shown on the consent screen.",
							Computed:    true,
						},
						"icon": schema.StringAttribute{
							Description: "The name of the Solar icon shown next to the scope. Null when the key icon is shown.",
							Computed:    true,
						},
						"policies": schema.ListAttribute{
							Description: "The names of the claim mapping policies that release claims with the scope.",
							Computed:    true,
							ElementType: types.StringType,
						},
						"created_at": schema.StringAttribute{
							Description: "The creation time of the custom scope in RFC3339 format.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *customScopesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.client = c
}

func (d *customScopesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	scopes, err := d.client.ListCustomScopes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading custom scopes", "Could not list the custom scopes: "+err.Error())
		return
	}

	state := customScopesDataSourceModel{CustomScopes: make([]customScopeDataSourceModel, 0, len(scopes.Data))}
	for _, scope := range scopes.Data {
		state.CustomScopes = append(state.CustomScopes, customScopeDataSourceModel{
			ID:          types.StringValue(scope.ID),
			Key:         types.StringValue(scope.Key),
			Name:        types.StringValue(scope.Name),
			Description: types.StringValue(scope.Description),
			Icon:        stringOrNull(scope.Icon),
			// Pocket ID returns null for a scope that no policy uses, which an expression can't take the length of
			Policies:  append([]string{}, scope.Policies...),
			CreatedAt: types.StringValue(scope.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

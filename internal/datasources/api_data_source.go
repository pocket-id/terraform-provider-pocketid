package datasources

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ datasource.DataSource              = &apiDataSource{}
	_ datasource.DataSourceWithConfigure = &apiDataSource{}
)

func NewAPIDataSource() datasource.DataSource {
	return &apiDataSource{}
}

type apiDataSource struct {
	client *client.Client
}

// apiDataSourceModel is an API as both the pocketid_api and the pocketid_apis data source return it
type apiDataSourceModel struct {
	ID                    types.String                            `tfsdk:"id"`
	Name                  types.String                            `tfsdk:"name"`
	Resource              types.String                            `tfsdk:"resource"`
	AccessTokenSigningAlg types.String                            `tfsdk:"access_token_signing_alg"`
	AllowCIMDClients      types.Bool                              `tfsdk:"allow_cimd_clients"`
	Permissions           map[string]apiPermissionDataSourceModel `tfsdk:"permissions"`
	CreatedAt             types.String                            `tfsdk:"created_at"`
}

type apiPermissionDataSourceModel struct {
	Name                  types.String `tfsdk:"name"`
	Description           types.String `tfsdk:"description"`
	Icon                  types.String `tfsdk:"icon"`
	AllowedForCIMDClients types.Bool   `tfsdk:"allowed_for_cimd_clients"`
}

// apiDataSourceAttributes returns the attributes of an API, which the pocketid_api data source changes to look an API up by two of them
func apiDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Description: "The ID of the API.",
			Computed:    true,
		},
		"name": schema.StringAttribute{
			Description: "The display name of the API.",
			Computed:    true,
		},
		"resource": schema.StringAttribute{
			Description: "The absolute URI that identifies the API. Clients send it as the resource parameter and access tokens carry it as their audience.",
			Computed:    true,
		},
		"access_token_signing_alg": schema.StringAttribute{
			Description: "The algorithm that signs the access tokens issued for the API. Null when the algorithm of the default key is used.",
			Computed:    true,
		},
		"allow_cimd_clients": schema.BoolAttribute{
			Description: "Whether every client registered through a Client ID Metadata Document may request tokens for the API that act for a signed-in user, without access of its own.",
			Computed:    true,
		},
		"permissions": schema.MapNestedAttribute{
			Description: "The permissions of the API by key, which is the scope clients request, such as orders:read.",
			Computed:    true,
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{
						Description: "The name shown to admins and on the consent screen.",
						Computed:    true,
					},
					"description": schema.StringAttribute{
						Description: "The description shown on the consent screen.",
						Computed:    true,
					},
					"icon": schema.StringAttribute{
						Description: "The name of the Solar icon shown next to the permission.",
						Computed:    true,
					},
					"allowed_for_cimd_clients": schema.BoolAttribute{
						Description: "Whether clients registered through a Client ID Metadata Document may request the permission once allow_cimd_clients is set.",
						Computed:    true,
					},
				},
			},
		},
		"created_at": schema.StringAttribute{
			Description: "The creation time of the API in RFC3339 format.",
			Computed:    true,
		},
	}
}

func (d *apiDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api"
}

func (d *apiDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := apiDataSourceAttributes()
	attributes["id"] = schema.StringAttribute{
		Description: "The ID of the API. Either id or resource must be provided.",
		Optional:    true,
		Computed:    true,
		Validators: []validator.String{
			stringvalidator.ExactlyOneOf(path.MatchRoot("resource")),
		},
	}
	attributes["resource"] = schema.StringAttribute{
		Description: "The absolute URI that identifies the API, which access tokens carry as their audience. Either id or resource must be provided.",
		Optional:    true,
		Computed:    true,
	}

	resp.Schema = schema.Schema{
		Description: "Retrieves an API from Pocket ID by its ID or by the URI that identifies it.",
		MarkdownDescription: "Retrieves an API from Pocket ID by its ID or by the URI that identifies it.\n\n" +
			"-> The API of Pocket ID itself always has the ID `00000000-0000-0000-0000-000000000000`, and its permissions are the scopes of Pocket ID.",
		Attributes: attributes,
	}
}

func (d *apiDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *apiDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data apiDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Pocket ID can only get an API by its ID, so one that is known by its URI is searched in the list
	var api *client.API
	if data.ID.IsNull() {
		apis, err := d.client.ListAPIs(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error reading API", "Could not list the APIs: "+err.Error())
			return
		}
		index := slices.IndexFunc(apis.Data, func(api client.API) bool { return api.Resource == data.Resource.ValueString() })
		if index < 0 {
			resp.Diagnostics.AddError("API not found", "No API has the resource "+data.Resource.ValueString())
			return
		}
		api = &apis.Data[index]
	} else {
		var err error
		api, err = d.client.GetAPI(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error reading API", "Could not read API ID "+data.ID.ValueString()+": "+err.Error())
			return
		}
	}

	data = newAPIDataSourceModel(api)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func newAPIDataSourceModel(api *client.API) apiDataSourceModel {
	// Pocket ID returns an empty string for a setting that isn't set
	optional := func(value string) types.String {
		if value == "" {
			return types.StringNull()
		}
		return types.StringValue(value)
	}

	permissions := make(map[string]apiPermissionDataSourceModel, len(api.Permissions))
	for _, permission := range api.Permissions {
		permissions[permission.Key] = apiPermissionDataSourceModel{
			Name:                  types.StringValue(permission.Name),
			Description:           types.StringPointerValue(permission.Description),
			Icon:                  optional(permission.Icon),
			AllowedForCIMDClients: types.BoolValue(permission.AllowedForCIMDClients),
		}
	}

	return apiDataSourceModel{
		ID:                    types.StringValue(api.ID),
		Name:                  types.StringValue(api.Name),
		Resource:              types.StringValue(api.Resource),
		AccessTokenSigningAlg: optional(api.AccessTokenSigningAlg),
		AllowCIMDClients:      types.BoolValue(api.AllowCIMDClients),
		Permissions:           permissions,
		CreatedAt:             types.StringValue(api.CreatedAt),
	}
}

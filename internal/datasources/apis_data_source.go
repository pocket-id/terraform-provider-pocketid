package datasources

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ datasource.DataSource              = &apisDataSource{}
	_ datasource.DataSourceWithConfigure = &apisDataSource{}
)

func NewAPIsDataSource() datasource.DataSource {
	return &apisDataSource{}
}

type apisDataSource struct {
	client *client.Client
}

type apisDataSourceModel struct {
	APIs []apiDataSourceModel `tfsdk:"apis"`
}

func (d *apisDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_apis"
}

func (d *apisDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves all APIs from Pocket ID, including the API of Pocket ID itself.",
		Attributes: map[string]schema.Attribute{
			"apis": schema.ListNestedAttribute{
				Description: "The APIs, with the API of Pocket ID itself first and the others by name.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: apiDataSourceAttributes(),
				},
			},
		},
	}
}

func (d *apisDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *apisDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	apis, err := d.client.ListAPIs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading APIs", "Could not list the APIs: "+err.Error())
		return
	}

	state := apisDataSourceModel{APIs: make([]apiDataSourceModel, 0, len(apis.Data))}
	for _, api := range apis.Data {
		state.APIs = append(state.APIs, newAPIDataSourceModel(&api))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

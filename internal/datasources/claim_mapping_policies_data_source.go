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
	_ datasource.DataSource              = &claimMappingPoliciesDataSource{}
	_ datasource.DataSourceWithConfigure = &claimMappingPoliciesDataSource{}
)

func NewClaimMappingPoliciesDataSource() datasource.DataSource {
	return &claimMappingPoliciesDataSource{}
}

type claimMappingPoliciesDataSource struct {
	client *client.Client
}

type claimMappingPoliciesDataSourceModel struct {
	ClaimMappingPolicies []claimMappingPolicyListItemModel `tfsdk:"claim_mapping_policies"`
}

type claimMappingPolicyListItemModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	IsDefault types.Bool   `tfsdk:"is_default"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (d *claimMappingPoliciesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_claim_mapping_policies"
}

func (d *claimMappingPoliciesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description:         "Retrieves all claim mapping policies from Pocket ID, including the built-in policy.",
		MarkdownDescription: "Retrieves all claim mapping policies from Pocket ID, including the built-in policy. Use `pocketid_claim_mapping_policy` to read the claims of a policy.",
		Attributes: map[string]schema.Attribute{
			"claim_mapping_policies": schema.ListNestedAttribute{
				Description: "The claim mapping policies.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "The ID of the claim mapping policy.",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "The display name of the policy.",
							Computed:    true,
						},
						"is_default": schema.BoolAttribute{
							Description: "Whether clients without a policy of their own follow this policy.",
							Computed:    true,
						},
						"created_at": schema.StringAttribute{
							Description: "The creation time of the policy in RFC3339 format.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *claimMappingPoliciesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *claimMappingPoliciesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	policies, err := d.client.ListClaimMappingPolicies(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading claim mapping policies", "Could not list the claim mapping policies: "+err.Error())
		return
	}

	state := claimMappingPoliciesDataSourceModel{ClaimMappingPolicies: make([]claimMappingPolicyListItemModel, 0, len(policies.Data))}
	for _, policy := range policies.Data {
		state.ClaimMappingPolicies = append(state.ClaimMappingPolicies, claimMappingPolicyListItemModel{
			ID:        types.StringValue(policy.ID),
			Name:      types.StringValue(policy.Name),
			IsDefault: types.BoolValue(policy.IsDefault),
			CreatedAt: types.StringValue(policy.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

package datasources

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

var (
	_ datasource.DataSource              = &claimMappingPolicyDataSource{}
	_ datasource.DataSourceWithConfigure = &claimMappingPolicyDataSource{}
)

func NewClaimMappingPolicyDataSource() datasource.DataSource {
	return &claimMappingPolicyDataSource{}
}

type claimMappingPolicyDataSource struct {
	client *client.Client
}

type claimMappingPolicyDataSourceModel struct {
	ID            types.String                           `tfsdk:"id"`
	Name          types.String                           `tfsdk:"name"`
	IsDefault     types.Bool                             `tfsdk:"is_default"`
	ClaimMappings map[string]claimMappingDataSourceModel `tfsdk:"claim_mappings"`
	CreatedAt     types.String                           `tfsdk:"created_at"`
}

type claimMappingDataSourceModel struct {
	SourceType  types.String `tfsdk:"source_type"`
	SourceValue types.String `tfsdk:"source_value"`
	Scopes      []string     `tfsdk:"scopes"`
	AccessToken types.Bool   `tfsdk:"access_token"`
	IDToken     types.Bool   `tfsdk:"id_token"`
	UserInfo    types.Bool   `tfsdk:"user_info"`
}

func (d *claimMappingPolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_claim_mapping_policy"
}

func (d *claimMappingPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Retrieves a claim mapping policy from Pocket ID by its ID or name.",
		MarkdownDescription: "Retrieves a claim mapping policy from Pocket ID by its ID or name.\n\n" +
			"-> The built-in policy always has the ID `00000000-0000-0000-0000-000000000000`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The ID of the claim mapping policy. Either id or name must be provided.",
				Optional:    true,
				Computed:    true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("name")),
					// The claim_mapping_policy_id of a client on the default policy is empty, for which Pocket ID would answer with the list of policies
					stringvalidator.LengthAtLeast(1),
				},
			},
			"name": schema.StringAttribute{
				Description: "The display name of the policy, which only one policy may have to look it up by name. Either id or name must be provided.",
				Optional:    true,
				Computed:    true,
			},
			"is_default": schema.BoolAttribute{
				Description: "Whether clients without a policy of their own follow this policy.",
				Computed:    true,
			},
			"claim_mappings": schema.MapNestedAttribute{
				Description: "The claims that clients on the policy receive, by the name of the claim.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"source_type": schema.StringAttribute{
							Description: "Where the value of the claim comes from, which is user_field, custom_claim or static.",
							Computed:    true,
						},
						"source_value": schema.StringAttribute{
							Description: "The user field, the key of the custom claim or the static value, depending on source_type.",
							Computed:    true,
						},
						"scopes": schema.SetAttribute{
							Description: "The scopes that release the claim, where the client has to request at least one of them.",
							Computed:    true,
							ElementType: types.StringType,
						},
						"access_token": schema.BoolAttribute{
							Description: "Whether the access token carries the claim.",
							Computed:    true,
						},
						"id_token": schema.BoolAttribute{
							Description: "Whether the ID token carries the claim.",
							Computed:    true,
						},
						"user_info": schema.BoolAttribute{
							Description: "Whether the userinfo endpoint returns the claim.",
							Computed:    true,
						},
					},
				},
			},
			"created_at": schema.StringAttribute{
				Description: "The creation time of the policy in RFC3339 format.",
				Computed:    true,
			},
		},
	}
}

func (d *claimMappingPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *claimMappingPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data claimMappingPolicyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Pocket ID can only get a policy by its ID, so one that is known by its name is searched in the list
	id := data.ID.ValueString()
	if data.ID.IsNull() {
		policies, err := d.client.ListClaimMappingPolicies(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Error reading claim mapping policy", "Could not list the claim mapping policies: "+err.Error())
			return
		}

		// Pocket ID allows several policies with the same name, where picking one could release the wrong claims
		var ids []string
		for _, policy := range policies.Data {
			if policy.Name == data.Name.ValueString() {
				ids = append(ids, policy.ID)
			}
		}
		if len(ids) != 1 {
			resp.Diagnostics.AddError("Error reading claim mapping policy", fmt.Sprintf("Expected one claim mapping policy with the name %s, found %d", data.Name.ValueString(), len(ids)))
			return
		}
		id = ids[0]
	}

	// The list leaves out the claim mappings, so the policy itself is read either way
	policy, err := d.client.GetClaimMappingPolicy(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading claim mapping policy", "Could not read claim mapping policy ID "+id+": "+err.Error())
		return
	}

	mappings := make(map[string]claimMappingDataSourceModel, len(policy.ClaimMappings))
	for _, mapping := range policy.ClaimMappings {
		mappings[mapping.ClaimName] = claimMappingDataSourceModel{
			SourceType:  types.StringValue(mapping.SourceType),
			SourceValue: types.StringValue(mapping.SourceValue),
			Scopes:      mapping.Scope,
			AccessToken: types.BoolValue(mapping.AccessToken),
			IDToken:     types.BoolValue(mapping.IDToken),
			UserInfo:    types.BoolValue(mapping.UserInfo),
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &claimMappingPolicyDataSourceModel{
		ID:            types.StringValue(policy.ID),
		Name:          types.StringValue(policy.Name),
		IsDefault:     types.BoolValue(policy.IsDefault),
		ClaimMappings: mappings,
		CreatedAt:     types.StringValue(policy.CreatedAt),
	})...)
}

package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	"github.com/pocket-id/terraform-provider-pocketid/internal/client"
)

func TestMapAPIClientToModelAllowedGroupsOrderInsensitive(t *testing.T) {
	ctx := context.Background()

	newAPIClient := func(groups ...client.UserGroup) *client.OIDCClient {
		return &client.OIDCClient{
			ID:                "client-1",
			Name:              "API Client",
			CallbackURLs:      []string{"https://example.com/callback"},
			AllowedUserGroups: groups,
		}
	}

	groupA := client.UserGroup{ID: "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d"}
	groupB := client.UserGroup{ID: "d4c3b2a1-f6e5-4b7a-9c8d-f0e1d2c3b4a5"}

	forward := mapAPIClientToModel(ctx, newAPIClient(groupA, groupB))
	reversed := mapAPIClientToModel(ctx, newAPIClient(groupB, groupA))

	assert.True(t,
		forward.AllowedUserGroups.Equal(reversed.AllowedUserGroups),
		"allowed_user_groups must compare equal regardless of API ordering, got %s vs %s",
		forward.AllowedUserGroups, reversed.AllowedUserGroups,
	)
	assert.Len(t, forward.AllowedUserGroups.Elements(), 2)
}

func TestMapAPIClientToModelNoFederatedIdentities(t *testing.T) {
	ctx := context.Background()

	api := &client.OIDCClient{
		ID:           "client-2",
		Name:         "No Fed",
		CallbackURLs: []string{"https://example.com/callback"},
	}

	model := mapAPIClientToModel(ctx, api)

	assert.True(t, model.FederatedIdentities.IsNull())
}

func TestLogoFlag(t *testing.T) {
	url := types.StringValue("https://example.com/logo.svg")
	none := types.StringNull()

	tests := []struct {
		name     string
		url      types.String
		priorURL types.String
		server   bool
		want     bool
	}{
		// The update response can predate the download, so a set URL wins.
		{"set by terraform", url, none, false, true},
		{"removed by terraform", none, url, true, false},
		{"unmanaged logo present", none, none, true, true},
		{"unmanaged no logo", none, none, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, types.BoolValue(tt.want), logoFlag(tt.url, tt.priorURL, tt.server))
		})
	}
}

// A setting that is not configured must stay out of the request even when its planned value is known from state
// Sending it would overwrite a change made in Pocket ID after the plan was created
func TestBuildCreateRequestSendsOnlyConfiguredSettings(t *testing.T) {
	plan := clientResourceModel{
		CallbackURLs: types.ListNull(types.StringType),
		Notes:        types.StringValue("from state"),
		SkipConsent:  types.BoolValue(true),
		Disabled:     types.BoolValue(false),
	}
	config := clientResourceModel{
		SkipConsent: types.BoolValue(true),
	}

	req := buildCreateRequestFromPlan(context.Background(), &plan, &config)

	assert.Nil(t, req.Notes)
	assert.Nil(t, req.Disabled)
	if assert.NotNil(t, req.SkipConsent) {
		assert.True(t, *req.SkipConsent)
	}
}

// A setting changed in Pocket ID between plan and apply must not replace its planned value, which Terraform would report as an inconsistent result
func TestResolveClientSettingsKeepsPlannedValues(t *testing.T) {
	plan := clientResourceModel{
		Disabled: types.BoolValue(false),
		Notes:    types.StringUnknown(),
	}

	resolveClientSettings(&plan, &client.OIDCClient{Disabled: true, Notes: "reported"})

	assert.Equal(t, types.BoolValue(false), plan.Disabled)
	assert.Equal(t, types.StringValue("reported"), plan.Notes)
}

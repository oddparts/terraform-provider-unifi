package unifi

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	helper "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// TestListFiltersAndNamesResults reads each of these list resources from a fake
// controller through one filter.
func TestListFiltersAndNamesResults(t *testing.T) {
	networks := wireCollection{path: "/api/s/default/rest/networkconf", v1: true, docs: []map[string]any{
		{"_id": "net-1", "name": "lan", "purpose": "corporate"},
		{"_id": "net-2", "name": "guests", "purpose": "guest"},
		{"_id": "net-3", "name": "tagged", "purpose": "vlan-only"},
		{"_id": "net-4", "name": "wan", "purpose": "wan"},
		{"_id": "net-5", "name": "client", "purpose": "vpn-client"},
		{"_id": "net-6", "name": "server", "purpose": "remote-user-vpn"},
		{"_id": "net-7", "name": "branch", "purpose": "site-vpn"},
	}}
	for _, tc := range []struct {
		source     func() list.ListResource
		collection wireCollection
		filter     map[string]string
		want       []string
	}{
		{
			NewNatListResource,
			wireCollection{path: "/v2/api/site/default/nat", docs: []map[string]any{
				{"_id": "nat-1", "description": "web", "type": "DNAT"},
				{"_id": "nat-2", "type": "MASQUERADE"},
			}},
			map[string]string{"type": "MASQUERADE"},
			[]string{"nat-2"},
		},
		{
			NewContentFilteringListResource,
			wireCollection{path: "/v2/api/site/default/content-filtering", docs: []map[string]any{
				{"_id": "cf-1", "name": "kids", "enabled": true},
				{"_id": "cf-2", "name": "guests", "enabled": false},
			}},
			map[string]string{"enabled": "true"},
			[]string{"kids"},
		},
		{
			NewOspfRouterListResource,
			wireCollection{path: "/v2/api/site/default/ospf/router", docs: []map[string]any{
				{"_id": "ospf-1", "router_id": "10.0.0.1"},
				{"_id": "ospf-2", "router_id": "10.0.0.2"},
			}},
			map[string]string{"router_id": "10.0.0.2"},
			[]string{"10.0.0.2"},
		},
		{
			NewHotspotPackageListResource,
			wireCollection{path: "/api/s/default/rest/hotspotpackage", v1: true, docs: []map[string]any{
				{"_id": "pkg-1", "name": "day"},
				{"_id": "pkg-2", "name": "week"},
			}},
			map[string]string{"name": "week"},
			[]string{"week"},
		},
		{NewNetworkListResource, networks, nil, []string{"lan", "guests", "tagged"}},
		{NewVPNClientListResource, networks, nil, []string{"client"}},
		{NewVPNServerListResource, networks, nil, []string{"server"}},
	} {
		t.Run(tc.want[0], func(t *testing.T) {
			filters := []any{}
			for name, value := range tc.filter {
				filters = append(filters, map[string]any{"name": name, "value": value})
			}
			var names []string
			for _, result := range listResults(t, tc.source(), lookupClient(t, &tc.collection), map[string]any{"filter": filters}) {
				if result.Diagnostics.HasError() {
					t.Fatal(result.Diagnostics)
				}
				names = append(names, result.DisplayName)
			}
			if !slices.Equal(names, tc.want) {
				t.Errorf("listed %q, want %q", names, tc.want)
			}
		})
	}
}

// listResults runs a list resource with a configuration of JSON-shaped values.
func listResults(t *testing.T, source list.ListResource, client *Client, config map[string]any) []list.ListResult {
	t.Helper()
	ctx := context.Background()
	var configured resource.ConfigureResponse
	checkedAs[resource.ResourceWithConfigure](t, source).Configure(ctx,
		resource.ConfigureRequest{ProviderData: client}, &configured)
	var configSchema list.ListResourceSchemaResponse
	source.ListResourceConfigSchema(ctx, list.ListResourceSchemaRequest{}, &configSchema)
	var managed resource.SchemaResponse
	checkedAs[resource.Resource](t, source).Schema(ctx, resource.SchemaRequest{}, &managed)
	var identity resource.IdentitySchemaResponse
	checkedAs[resource.ResourceWithIdentity](t, source).IdentitySchema(ctx, resource.IdentitySchemaRequest{}, &identity)
	stream := &list.ListResultsStream{}
	source.List(ctx, list.ListRequest{
		Config: tfsdk.Config{
			Schema: configSchema.Schema, Raw: tfValue(t, configSchema.Schema.Type().TerraformType(ctx), config),
		},
		ResourceSchema:         managed.Schema,
		ResourceIdentitySchema: identity.IdentitySchema,
	}, stream)
	return slices.Collect(stream.Results)
}

func TestAccList_natContentFilteringOSPFHotspotPackage(t *testing.T) {
	for _, typeName := range []string{
		"unifi_nat", "unifi_content_filtering", "unifi_ospf_router", "unifi_hotspot_package",
	} {
		t.Run(typeName, func(t *testing.T) {
			helper.Test(t, helper.TestCase{
				PreCheck:                 func() { preCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				TerraformVersionChecks: []tfversion.TerraformVersionCheck{
					tfversion.SkipBelow(tfversion.Version1_14_0),
				},
				Steps: []helper.TestStep{{
					Query: true,
					Config: `
provider "unifi" {}
list "` + typeName + `" "test" {
  provider = unifi
  config {}
}
`,
					QueryResultChecks: []querycheck.QueryResultCheck{
						querycheck.ExpectLengthAtLeast(typeName+".test", 0),
					},
				}},
			})
		})
	}
}

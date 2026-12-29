package unifi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	ui "oddparts.dev/go-unifi/unifi"
)

// globalConfigNetworkServer answers the singleton's GET with body for any
// site, recording which sites were asked for. The controller's object at
// this path carries no _id on any lane the acceptance suite runs.
func globalConfigNetworkServer(t *testing.T, body string) (*Client, *[]string) {
	t.Helper()
	var sites []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/proxy/network/status" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.1.61"}}`))
			return
		}
		rest, ok := strings.CutPrefix(req.URL.Path, "/proxy/network/v2/api/site/")
		site, ok2 := strings.CutSuffix(rest, "/global/config/network")
		if !ok || !ok2 || req.Method != http.MethodGet {
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		sites = append(sites, site)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	return &Client{ApiClient: api, Site: "default"}, &sites
}

func globalConfigNetworkHarness(t *testing.T, client *Client) (
	*globalConfigNetworkKitResource, tfsdk.State, tfsdk.ResourceIdentity,
) {
	t.Helper()
	ctx := context.Background()
	r := newGlobalConfigNetworkKitResource()
	configureResp := &fwresource.ConfigureResponse{}
	r.Configure(ctx, fwresource.ConfigureRequest{ProviderData: client}, configureResp)
	if configureResp.Diagnostics.HasError() {
		t.Fatalf("configure: %v", configureResp.Diagnostics)
	}
	schemaResp := &fwresource.SchemaResponse{}
	r.Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	identityResp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, fwresource.IdentitySchemaRequest{}, identityResp)
	identity := tfsdk.ResourceIdentity{Schema: identityResp.IdentitySchema}
	identity.Raw = tftypes.NewValue(identityResp.IdentitySchema.Type().TerraformType(ctx), nil)
	state := tfsdk.State{Schema: schemaResp.Schema}
	state.Raw = tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)
	return r, state, identity
}

// The plan of `resource "unifi_global_config_network" "x" {}`: every
// attribute is computed, so all are unknown but the site, left to the
// provider's default.
func globalConfigNetworkEmptyPlan() globalConfigNetworkKitModel {
	unknownList := types.ListUnknown(types.StringType)
	return globalConfigNetworkKitModel{
		ID:                                 types.StringUnknown(),
		Site:                               types.StringUnknown(),
		DefaultSecurityPosture:             types.StringUnknown(),
		FloodUnknownMulticastForNetworkIDs: unknownList,
		IGMPFastleaveForNetworkIDs:         unknownList,
		IGMPSnoopingFor:                    types.StringUnknown(),
		IGMPSnoopingForNetworkIDs:          unknownList,
		MdnsEnabledFor:                     types.StringUnknown(),
		MdnsEnabledForNetworkIDs:           unknownList,
		Timeouts:                           timeouts.Value{Object: types.ObjectNull(dnsRecordTimeoutTypes)},
	}
}

// Acceptance run 3016 failed on every lane: the create adopts the site's
// configuration by reading it, the read carries no _id, and the kit refused
// the empty id as a create the controller had silently dropped. The site is
// the singleton's identity, so the id is the site, with or without an _id.
func TestGlobalConfigNetworkCreateIdentifiesTheObjectBySite(t *testing.T) {
	for name, body := range map[string]string{
		"no _id":   `{"mdns_enabled_for":"all","igmp_snooping_for":"none"}`,
		"with _id": `{"_id":"5f3e9b2c4ee8cb0f1f4a1234","mdns_enabled_for":"all"}`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			client, sites := globalConfigNetworkServer(t, body)
			r, state, identity := globalConfigNetworkHarness(t, client)
			plan := tfsdk.Plan(state)
			if diags := plan.Set(ctx, globalConfigNetworkEmptyPlan()); diags.HasError() {
				t.Fatalf("set the plan: %v", diags)
			}
			config := state
			empty := types.ListNull(types.StringType)
			if diags := config.Set(ctx, globalConfigNetworkKitModel{
				FloodUnknownMulticastForNetworkIDs: empty, IGMPFastleaveForNetworkIDs: empty,
				IGMPSnoopingForNetworkIDs: empty, MdnsEnabledForNetworkIDs: empty,
				Timeouts: timeouts.Value{Object: types.ObjectNull(dnsRecordTimeoutTypes)},
			}); diags.HasError() {
				t.Fatalf("set the configuration: %v", diags)
			}
			resp := &fwresource.CreateResponse{State: state, Identity: &identity}
			r.Create(ctx, fwresource.CreateRequest{Plan: plan, Config: tfsdk.Config(config)}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create: %v", resp.Diagnostics)
			}
			var got globalConfigNetworkKitModel
			if diags := resp.State.Get(ctx, &got); diags.HasError() {
				t.Fatalf("read back the state: %v", diags)
			}
			if got.ID.ValueString() != "default" || got.Site.ValueString() != "default" {
				t.Errorf("id = %q, site = %q, want both the site, default",
					got.ID.ValueString(), got.Site.ValueString())
			}
			if got.MdnsEnabledFor.ValueString() != "all" {
				t.Errorf("mdns_enabled_for = %q, want the stored all", got.MdnsEnabledFor.ValueString())
			}
			if len(*sites) != 1 || (*sites)[0] != "default" {
				t.Errorf("read sites %v, want one read of default", *sites)
			}
		})
	}
}

// The import handle is the site name, and it has to set the site as well
// as the id: Read addresses the object by site alone, so an id without its
// site would read the provider's default site instead.
func TestGlobalConfigNetworkImportsBySiteName(t *testing.T) {
	ctx := context.Background()
	client, sites := globalConfigNetworkServer(t, `{"mdns_enabled_for":"all"}`)
	r, state, identity := globalConfigNetworkHarness(t, client)

	importResp := &fwresource.ImportStateResponse{State: state, Identity: &identity}
	r.ImportState(ctx, fwresource.ImportStateRequest{ID: "branch"}, importResp)
	if importResp.Diagnostics.HasError() {
		t.Fatalf("import: %v", importResp.Diagnostics)
	}

	readResp := &fwresource.ReadResponse{State: importResp.State, Identity: importResp.Identity}
	r.Read(ctx, fwresource.ReadRequest{State: importResp.State, Identity: importResp.Identity}, readResp)
	if readResp.Diagnostics.HasError() {
		t.Fatalf("read after import: %v", readResp.Diagnostics)
	}
	var got globalConfigNetworkKitModel
	if diags := readResp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read back the state: %v", diags)
	}
	if got.ID.ValueString() != "branch" || got.Site.ValueString() != "branch" {
		t.Errorf("id = %q, site = %q, want both the imported site, branch",
			got.ID.ValueString(), got.Site.ValueString())
	}
	if len(*sites) != 1 || (*sites)[0] != "branch" {
		t.Errorf("read sites %v, want one read of branch", *sites)
	}
}

// The kit's generic "site:id" handle is refused: the singleton has no id
// apart from its site, so a second part could only disagree with the first.
func TestGlobalConfigNetworkImportRefusesTwoPartHandle(t *testing.T) {
	ctx := context.Background()
	client, _ := globalConfigNetworkServer(t, `{}`)
	r, state, identity := globalConfigNetworkHarness(t, client)
	resp := &fwresource.ImportStateResponse{State: state, Identity: &identity}
	r.ImportState(ctx, fwresource.ImportStateRequest{ID: "default:5f3e9b2c4ee8cb0f1f4a1234"}, resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("a site:id handle was accepted for a resource identified by its site alone")
	}
}

package unifi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/iptypes"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"oddparts.dev/go-unifi/unifi"
)

func TestAccSiteToSiteVPNList_empty(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{{
			Query: true,
			Config: `
provider "unifi" {}
list "unifi_site_to_site_vpn" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLength("unifi_site_to_site_vpn.test", 0),
			},
		}},
	})
}

// TestSiteToSiteVPNModelRoundTrip validates the model <-> go-unifi Network
// conversion. A unit test because the dockerized acceptance controller has
// no WAN/peer to establish an IPsec tunnel.
func TestSiteToSiteVPNModelRoundTrip(t *testing.T) {
	ctx := context.Background()

	subnets, d := types.ListValueFrom(
		ctx,
		types.StringType,
		[]string{"192.0.2.0/24", "198.51.100.0/24"},
	)
	if d.HasError() {
		t.Fatalf("building remote_subnets: %v", d)
	}
	model := &siteToSiteVpnKitModel{
		Name:          types.StringValue("HQ-to-Branch"),
		Enabled:       types.BoolValue(true),
		Interface:     types.StringValue("wan"),
		PeerIP:        iptypes.NewIPv4AddressValue("203.0.113.9"),
		KeyExchange:   types.StringValue("ikev2"),
		PreSharedKey:  types.StringValue("s3cret-psk"),
		RemoteSubnets: subnets,
		Profile:       types.StringValue("customized"),
		IKEEncryption: types.StringValue("aes256"),
		IKEDhGroup:    types.Int64Value(14),
		PFS:           types.BoolValue(true),
	}

	requireSiteToSiteVPNBody(t, model, map[string]any{
		"ipsec_peer_ip":          "203.0.113.9",
		"x_ipsec_pre_shared_key": "s3cret-psk",
		"ipsec_dh_group":         float64(14),
		"ipsec_ike_dh_group":     float64(14),
		"ipsec_encryption":       "aes256",
		"ipsec_ike_encryption":   "aes256",
		"ipsec_pfs":              true,
		"remote_vpn_subnets":     []any{"192.0.2.0/24", "198.51.100.0/24"},
	})

	apiNetwork := &unifi.Network{
		ID:                "net-1",
		Name:              unifi.Ptr("HQ-to-Branch"),
		Purpose:           new(unifi.PurposeSiteVPN),
		Enabled:           true,
		VPNType:           unifi.Ptr("ipsec-vpn"),
		IPSecInterface:    unifi.Ptr("wan"),
		IPSecPeerIP:       unifi.Ptr("203.0.113.9"),
		IPSecKeyExchange:  unifi.Ptr("ikev2"),
		IPSecPreSharedKey: unifi.Ptr("echoed-by-controller"),
		IPSecPfs:          new(true),
		RemoteVPNSubnets:  []string{"192.0.2.0/24", "198.51.100.0/24"},
	}
	out := &siteToSiteVpnKitModel{}
	if diags := siteToSiteVPNKitSpec().ToModel(ctx, apiNetwork, out, "default"); diags.HasError() {
		t.Fatalf("networkToModel: %v", diags)
	}
	if out.ID.ValueString() != "net-1" {
		t.Errorf("ID = %q, want net-1", out.ID.ValueString())
	}
	if out.PeerIP.ValueString() != "203.0.113.9" {
		t.Errorf("PeerIP = %q", out.PeerIP.ValueString())
	}
	if l := len(out.RemoteSubnets.Elements()); l != 2 {
		t.Errorf("RemoteSubnets length = %d, want 2", l)
	}
}

func TestNewSiteToSiteVPNResource(t *testing.T) {
	r := NewSiteToSiteVPNResource()
	if r == nil {
		t.Fatal("NewSiteToSiteVPNResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
}

func TestNewSiteToSiteVPNListResource(t *testing.T) {
	r := NewSiteToSiteVPNListResource()
	if r == nil {
		t.Fatal("NewSiteToSiteVPNListResource() returned nil")
	}
	if _, ok := r.(fwlist.ListResourceWithConfigure); !ok {
		t.Error("expected ListResourceWithConfigure interface")
	}
}

func Test_siteToSiteVPNResource_IdentitySchema(t *testing.T) {
	r := newSiteToSiteVPNKitResource()
	resp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(context.Background(), fwresource.IdentitySchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Errorf("IdentitySchema() produced errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.IdentitySchema.Attributes["id"]; !ok {
		t.Error("IdentitySchema missing 'id' attribute")
	}
}

func Test_siteToSiteVPNResource_UpgradeState(t *testing.T) {
	r := newSiteToSiteVPNKitResource()
	upgraders := r.UpgradeState(context.Background())
	if _, ok := upgraders[0]; !ok {
		t.Error("expected state upgrader for version 0")
	}
}

func Test_siteToSiteVPNResource_siteOrDefault(t *testing.T) {
	t.Run("non-empty site is returned as-is", func(t *testing.T) {
		r := newSiteToSiteVPNKitResource()
		r.DefaultSite = "fallback"
		got := r.Site(&siteToSiteVpnKitModel{Site: types.StringValue("custom")})
		if got != "custom" {
			t.Errorf("got %q, want %q", got, "custom")
		}
	})
	t.Run("empty site falls back to client site", func(t *testing.T) {
		r := newSiteToSiteVPNKitResource()
		r.DefaultSite = "default"
		got := r.Site(&siteToSiteVpnKitModel{Site: types.StringValue("")})
		if got != "default" {
			t.Errorf("got %q, want %q", got, "default")
		}
	})
}

func Test_siteToSiteVPNResource_modelToNetwork(t *testing.T) {
	ctx := context.Background()

	t.Run("basic fields are set", func(t *testing.T) {
		subnets, d := types.ListValueFrom(ctx, types.StringType, []string{"10.0.0.0/24"})
		if d.HasError() {
			t.Fatalf("building subnets: %v", d)
		}
		model := &siteToSiteVpnKitModel{
			Name:          types.StringValue("test-vpn"),
			Enabled:       types.BoolValue(true),
			Interface:     types.StringValue("wan"),
			PeerIP:        iptypes.NewIPv4AddressValue("1.2.3.4"),
			KeyExchange:   types.StringValue("ikev2"),
			PreSharedKey:  types.StringValue("psk"),
			RemoteSubnets: subnets,
			PFS:           types.BoolValue(true),
		}
		requireSiteToSiteVPNBody(t, model, map[string]any{
			"enabled": true, "ipsec_pfs": true, "remote_vpn_subnets": []any{"10.0.0.0/24"},
		})
	})

	t.Run("null optional fields are left out", func(t *testing.T) {
		subnets, _ := types.ListValueFrom(ctx, types.StringType, []string{"10.0.0.0/24"})
		model := &siteToSiteVpnKitModel{
			Name:          types.StringValue("vpn"),
			Interface:     types.StringNull(),
			PeerIP:        iptypes.NewIPv4AddressNull(),
			IKEEncryption: types.StringNull(),
			RemoteSubnets: subnets,
		}
		requireSiteToSiteVPNBody(t, model, map[string]any{"ipsec_interface": nil, "ipsec_encryption": nil})
	})
}

func Test_siteToSiteVPNResource_networkToModel(t *testing.T) {
	ctx := context.Background()

	t.Run("basic fields are populated", func(t *testing.T) {
		name := "my-vpn"
		iface := "wan"
		network := &unifi.Network{
			ID:             "net-42",
			Name:           &name,
			Purpose:        new(unifi.PurposeSiteVPN),
			Enabled:        true,
			IPSecInterface: &iface,
			RemoteVPNSubnets: []string{
				"192.168.10.0/24",
			},
		}
		model := &siteToSiteVpnKitModel{}
		diags := siteToSiteVPNKitSpec().ToModel(ctx, network, model, "site1")
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "net-42" {
			t.Errorf("ID = %q, want net-42", model.ID.ValueString())
		}
		if model.Site.ValueString() != "site1" {
			t.Errorf("Site = %q, want site1", model.Site.ValueString())
		}
		if model.Name.ValueString() != "my-vpn" {
			t.Errorf("Name = %q, want my-vpn", model.Name.ValueString())
		}
		if !model.Enabled.ValueBool() {
			t.Error("Enabled should be true")
		}
		if l := len(model.RemoteSubnets.Elements()); l != 1 {
			t.Errorf("RemoteSubnets length = %d, want 1", l)
		}
	})

	t.Run("nil pointer fields produce null values", func(t *testing.T) {
		network := &unifi.Network{
			ID:              "net-99",
			IPSecInterface:  nil,
			IPSecEncryption: nil,
		}
		model := &siteToSiteVpnKitModel{}
		diags := siteToSiteVPNKitSpec().ToModel(ctx, network, model, "default")
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if !model.Interface.IsNull() {
			t.Errorf(
				"Interface should be null for nil pointer, got %q",
				model.Interface.ValueString(),
			)
		}
		if !model.IKEEncryption.IsNull() {
			t.Errorf(
				"IKEEncryption should be null for nil pointer, got %q",
				model.IKEEncryption.ValueString(),
			)
		}
	})
}

func Test_siteToSiteVPNResource_ListResourceConfigSchema(t *testing.T) {
	r := newSiteToSiteVPNKitResource()
	resp := &fwlist.ListResourceSchemaResponse{}
	r.ListResourceConfigSchema(context.Background(), fwlist.ListResourceSchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Errorf("ListResourceConfigSchema() produced errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.Schema.Attributes["site"]; !ok {
		t.Error("ListResourceConfigSchema missing 'site' attribute")
	}
}

// requireSiteToSiteVPNBody checks members of what creating model writes; a
// nil one must be absent.
func requireSiteToSiteVPNBody(t *testing.T, model *siteToSiteVpnKitModel, want map[string]any) {
	t.Helper()
	body, diags := siteToSiteVPNKitSpec().PatchBody(t.Context(), model, nil)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	for name, value := range want {
		if !reflect.DeepEqual(body[name], value) {
			t.Errorf("%s = %v, want %v", name, body[name], value)
		}
	}
}

// Leaving either out when false would make a setting that can be turned on
// but never off.
func TestSiteToSiteVPNWritesFalsePFSAndDynamicRouting(t *testing.T) {
	for _, on := range []bool{true, false} {
		requireSiteToSiteVPNBody(t, &siteToSiteVpnKitModel{
			Name: types.StringValue("vpn"), PFS: types.BoolValue(on), DynamicRouting: types.BoolValue(on),
		}, map[string]any{"ipsec_pfs": on, "ipsec_dynamic_routing": on})
	}
}

func Test_siteToSiteVPNKitResource_ConfigValidators(t *testing.T) {
	r := newSiteToSiteVPNKitResource()
	validators := r.ConfigValidators(context.Background())
	if len(validators) == 0 {
		t.Error("expected at least one config validator")
	}
}

func Test_siteToSiteVPNRemoteSubnetsConfigValidator_Description(t *testing.T) {
	v := &siteToSiteVPNRemoteSubnetsConfigValidator{}
	want := "remote_subnets must hold at least one subnet unless dynamic_routing is true"
	if got := v.Description(context.Background()); got != want {
		t.Errorf("Description() = %q, want %q", got, want)
	}
}

func Test_siteToSiteVPNRemoteSubnetsConfigValidator_MarkdownDescription(t *testing.T) {
	v := &siteToSiteVPNRemoteSubnetsConfigValidator{}
	want := "remote_subnets must hold at least one subnet unless dynamic_routing is true"
	if got := v.MarkdownDescription(context.Background()); got != want {
		t.Errorf("MarkdownDescription() = %q, want %q", got, want)
	}
}

// Test_siteToSiteVPNRemoteSubnetsConfigValidator_ValidateResource builds a
// real schema-backed config, the same shape
// Test_staticRouteIPVersionValidator_ValidateResource uses, and exercises
// both sides of upstream's #433 fix: empty remote_subnets is rejected with
// dynamic_routing off, and allowed once it's on.
func Test_siteToSiteVPNRemoteSubnetsConfigValidator_ValidateResource(t *testing.T) {
	ctx := context.Background()
	schemaResp := &fwresource.SchemaResponse{}
	newSiteToSiteVPNKitResource().Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", schemaResp.Diagnostics)
	}

	configFor := func(t *testing.T, dynamicRouting types.Bool, subnets []string) tfsdk.Config {
		t.Helper()
		remoteSubnets := types.ListNull(types.StringType)
		if subnets != nil {
			var diags diag.Diagnostics
			remoteSubnets, diags = types.ListValueFrom(ctx, types.StringType, subnets)
			if diags.HasError() {
				t.Fatalf("building remote_subnets: %v", diags)
			}
		}
		model := siteToSiteVpnKitModel{
			ID:             types.StringNull(),
			Site:           types.StringNull(),
			Name:           types.StringValue("HQ-to-Branch"),
			Enabled:        types.BoolValue(true),
			Interface:      types.StringNull(),
			PeerIP:         iptypes.NewIPv4AddressValue("203.0.113.9"),
			LocalIP:        iptypes.NewIPv4AddressNull(),
			KeyExchange:    types.StringNull(),
			PreSharedKey:   types.StringNull(),
			PreSharedKeyWO: types.StringNull(),
			RemoteSubnets:  remoteSubnets,
			Profile:        types.StringNull(),
			IKEEncryption:  types.StringNull(),
			IKEHash:        types.StringNull(),
			IKEDhGroup:     types.Int64Null(),
			IKELifetime:    timetypes.NewGoDurationNull(),
			ESPEncryption:  types.StringNull(),
			ESPHash:        types.StringNull(),
			ESPDhGroup:     types.Int64Null(),
			ESPLifetime:    timetypes.NewGoDurationNull(),
			PFS:            types.BoolNull(),
			DynamicRouting: dynamicRouting,
			RouteDistance:  types.Int64Null(),
			Timeouts:       timeoutsNullValue(),
		}
		staging := tfsdk.State{Schema: schemaResp.Schema}
		if diags := staging.Set(ctx, model); diags.HasError() {
			t.Fatalf("set the config: %v", diags)
		}
		return tfsdk.Config{Schema: schemaResp.Schema, Raw: staging.Raw}
	}

	tests := []struct {
		name           string
		dynamicRouting types.Bool
		subnets        []string
		wantError      bool
	}{
		{"static_with_subnets", types.BoolValue(false), []string{"192.0.2.0/24"}, false},
		{"static_with_no_subnets", types.BoolValue(false), []string{}, true},
		{"static_unset_with_no_subnets", types.BoolNull(), []string{}, true},
		{"dynamic_with_no_subnets", types.BoolValue(true), []string{}, false},
		{"dynamic_with_subnets", types.BoolValue(true), []string{"192.0.2.0/24"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := &siteToSiteVPNRemoteSubnetsConfigValidator{}
			resp := &fwresource.ValidateConfigResponse{}
			v.ValidateResource(ctx, fwresource.ValidateConfigRequest{
				Config: configFor(t, tt.dynamicRouting, tt.subnets),
			}, resp)
			if got := resp.Diagnostics.HasError(); got != tt.wantError {
				t.Errorf("dynamic_routing=%v subnets=%v: got error=%v, want %v (diags: %v)",
					tt.dynamicRouting, tt.subnets, got, tt.wantError, resp.Diagnostics)
			}
		})
	}
}

func TestSiteToSiteVPNPreSharedKeyWOVersion(t *testing.T) {
	ctx := context.Background()
	schemaResp := &fwresource.SchemaResponse{}
	r := newSiteToSiteVPNKitResource()
	r.Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	attr, ok := schemaResp.Schema.Attributes["pre_shared_key_wo_version"].(schema.Int64Attribute)
	if !ok {
		t.Fatalf("schema missing pre_shared_key_wo_version Int64Attribute")
	}
	if !attr.IsOptional() {
		t.Error("pre_shared_key_wo_version must be Optional")
	}

	var lastPut map[string]any
	stored := map[string]any{
		"_id": "s2s-1", "name": "HQ", "purpose": "site-vpn", "vpn_type": "ipsec-vpn",
		"enabled": true, "ipsec_peer_ip": "203.0.113.9", "x_ipsec_pre_shared_key": "old-psk",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(req.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
		case req.Method == http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			lastPut = body
			for k, v := range body {
				stored[k] = v
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{stored}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"meta": map[string]any{"rc": "ok"}, "data": []any{stored}})
		}
	}))
	defer server.Close()
	api, err := unifi.New(ctx, &unifi.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("api client: %v", err)
	}
	r.Configure(ctx, fwresource.ConfigureRequest{ProviderData: &Client{ApiClient: api, Site: "default"}}, &fwresource.ConfigureResponse{})

	identityResp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, fwresource.IdentitySchemaRequest{}, identityResp)
	identity := tfsdk.ResourceIdentity{
		Schema: identityResp.IdentitySchema,
		Raw:    tftypes.NewValue(identityResp.IdentitySchema.Type().TerraformType(ctx), nil),
	}

	makeState := func(wo, ver any) tfsdk.State {
		s := tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		}
		for k, v := range map[string]any{
			"id":                        types.StringValue("s2s-1"),
			"site":                      types.StringValue("default"),
			"name":                      types.StringValue("HQ"),
			"enabled":                   types.BoolValue(true),
			"peer_ip":                   iptypes.NewIPv4AddressValue("203.0.113.9"),
			"pre_shared_key":            types.StringNull(),
			"pre_shared_key_wo":         wo,
			"pre_shared_key_wo_version": ver,
		} {
			if d := s.SetAttribute(ctx, path.Root(k), v); d.HasError() {
				t.Fatalf("set %s: %v", k, d)
			}
		}
		return s
	}

	prior := makeState(types.StringNull(), types.Int64Value(1))
	planState := makeState(types.StringNull(), types.Int64Value(2))
	cfgState := makeState(types.StringValue("rotated-psk"), types.Int64Value(2))
	updResp := &fwresource.UpdateResponse{State: prior, Identity: &identity}
	r.Update(ctx, fwresource.UpdateRequest{
		State:  prior,
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: planState.Raw},
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfgState.Raw},
	}, updResp)
	if updResp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", updResp.Diagnostics)
	}
	if got, _ := lastPut["x_ipsec_pre_shared_key"].(string); got != "rotated-psk" {
		t.Errorf("PUT x_ipsec_pre_shared_key = %q, want %q", got, "rotated-psk")
	}

	readResp := &fwresource.ReadResponse{State: updResp.State, Identity: &identity}
	r.Read(ctx, fwresource.ReadRequest{State: updResp.State}, readResp)
	if readResp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", readResp.Diagnostics)
	}
	var gotPSK, gotWO types.String
	var gotVer types.Int64
	_ = readResp.State.GetAttribute(ctx, path.Root("pre_shared_key"), &gotPSK)
	_ = readResp.State.GetAttribute(ctx, path.Root("pre_shared_key_wo"), &gotWO)
	_ = readResp.State.GetAttribute(ctx, path.Root("pre_shared_key_wo_version"), &gotVer)
	if !gotPSK.IsNull() || !gotWO.IsNull() || gotVer.ValueInt64() != 2 {
		t.Errorf("post-read state psk=%v wo=%v version=%v, want null/null/2", gotPSK, gotWO, gotVer)
	}
}

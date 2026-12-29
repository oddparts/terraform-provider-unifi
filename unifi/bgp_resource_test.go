package unifi

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/go-unifi/unifi"
)

// TestAccBGPConfig_basic and TestAccBGPConfig_structured follow what the
// controller under test can do. bgp/config answers 404 ("not found:
// type=*unifi.BGPConfig") unless the site has an adopted BGP-capable gateway,
// so each test reads the site's devices first: without one it expects that
// exact error, and with one it creates, reads, imports and destroys the
// config. The pattern is specific rather than ".*", so a broken provider or
// a down controller cannot pass for an unsupported endpoint.
//
// Both write the site's single BGP config, so they run serially.
func TestAccBGPConfig_basic(t *testing.T) {
	resource.Test(t, testAccBGPCase(t, testAccBGPConfigConfig,
		resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("unifi_bgp.test", "description", "Test BGP configuration"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "enabled", "true"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "config",
				"router bgp 65001\n neighbor 192.168.1.1 remote-as 65002"),
		), nil))
}

const testAccBGPConfigConfig = `
resource "unifi_bgp" "test" {
	config      = "router bgp 65001\n neighbor 192.168.1.1 remote-as 65002"
	description = "Test BGP configuration"
	enabled     = true
}
`

func TestAccBGPConfig_structured(t *testing.T) {
	resource.Test(t, testAccBGPCase(t, testAccBGPConfigStructured,
		resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("unifi_bgp.test", "description", "BGP"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "enabled", "true"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "asn", "65000"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "router_id", "10.0.0.1"),
			resource.TestCheckResourceAttr("unifi_bgp.test", "peers.#", "1"),
			resource.TestMatchResourceAttr("unifi_bgp.test", "config",
				regexp.MustCompile(`(?m)^router bgp 65000$`)),
			resource.TestMatchResourceAttr("unifi_bgp.test", "config",
				regexp.MustCompile(`neighbor CILIUM remote-as 65001`)),
		),
		// The controller stores only the rendered FRR config, so an import
		// cannot recover the structured attributes it was rendered from.
		[]string{"asn", "router_id", "peers"}))
}

// testAccBGPCase is the test case for config: the expected 404 on a site
// without a BGP-capable gateway, or the full round trip on one that has one.
func testAccBGPCase(
	t *testing.T, config string, check resource.TestCheckFunc, importIgnore []string,
) resource.TestCase {
	t.Helper()
	tc := resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
	}
	if !testAccSiteHasBGPGateway(t) {
		tc.Steps = []resource.TestStep{{
			Config:      config,
			ExpectError: regexp.MustCompile(`not found: type=\*unifi\.BGPConfig`),
		}}
		return tc
	}
	tc.CheckDestroy = testAccBGPCheckDestroy
	tc.Steps = []resource.TestStep{
		{Config: config, Check: check},
		{Config: config, PlanOnly: true},
		{
			ResourceName:            "unifi_bgp.test",
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: importIgnore,
		},
	}
	return tc
}

// testAccSiteHasBGPGateway reads the site's raw device documents from the
// controller. The typed Device does not carry udapi_caps or udapi_version, so
// it cannot answer this. Without TF_ACC there is no controller, and
// resource.Test skips anyway.
func testAccSiteHasBGPGateway(t *testing.T) bool {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		return false
	}
	base, client := rawWireSession(t)
	path := "/api/s/" + testAccDeviceSite() + "/stat/device"
	devices, ok := rawDocuments(t, base, client, path)
	if !ok {
		t.Fatalf("GET %s failed: cannot learn whether the site has a BGP-capable gateway", path)
	}
	has, err := bgpCapableGatewayAdopted(devices)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("site %q has an adopted BGP-capable gateway: %t", testAccDeviceSite(), has)
	return has
}

// bgpUdapiCapability is the udapi_caps bit the controller requires before it
// serves bgp/config. go-unifi measured the gate
// (cmd/fields/gateway_seeded_uos_integration_test.go,
// TestIntegrationSeededUOSBgpConfig): the BGP service throws
// api.err.BgpUnsupportedDevice unless the site's gateway reports
// supportsUdapiRoutesBgp, which is hasUdapiCapability(1<<22) against the
// udapi_caps bitmap on the device document. The gate reads the stored
// udapi_caps alone; udapi_version only decides whether newer firmware gets
// its caps stored at all. An acceptance run confirmed it: the emulated UXGENT
// reports udapi_caps without udapi_version, and the controller served BGP.
const bgpUdapiCapability = 1 << 22

// bgpCapableGatewayAdopted reports whether an adopted device stores
// udapi_caps with bgpUdapiCapability set. An adopted device that reports
// udapi_version but no udapi_caps is an error naming the device: the gate
// cannot be judged from it, and guessing either way would pick the wrong
// branch. A device that reports neither takes no part in the gate.
func bgpCapableGatewayAdopted(devices []map[string]any) (bool, error) {
	capable := false
	for _, d := range devices {
		if adopted, _ := d["adopted"].(bool); !adopted {
			continue
		}
		_, hasVersion := d["udapi_version"]
		caps, hasCaps := d["udapi_caps"]
		if !hasVersion && !hasCaps {
			continue
		}
		device := fmt.Sprintf("device %v (mac %v, model %v, type %v)", d["name"], d["mac"], d["model"], d["type"])
		if !hasCaps {
			return false, fmt.Errorf("adopted %s reports udapi_version but no udapi_caps, "+
				"so the BGP capability gate cannot be judged", device)
		}
		bits, err := bgpUdapiCaps(caps)
		if err != nil {
			return false, fmt.Errorf("adopted %s: %w", device, err)
		}
		if bits&bgpUdapiCapability != 0 {
			capable = true
		}
	}
	return capable, nil
}

// bgpUdapiCaps reads udapi_caps as JSON decodes it: a number, or a string
// holding one.
func bgpUdapiCaps(raw any) (int64, error) {
	switch v := raw.(type) {
	case float64:
		return int64(v), nil
	case string:
		bits, err := strconv.ParseInt(v, 0, 64)
		if err != nil {
			return 0, fmt.Errorf("udapi_caps %q is not a number: %w", v, err)
		}
		return bits, nil
	default:
		return 0, fmt.Errorf("udapi_caps is %T, not a number", raw)
	}
}

// testAccBGPCheckDestroy fails when the site still holds the config the test
// created.
func testAccBGPCheckDestroy(state *terraform.State) error {
	client, err := testAccRawClient(context.Background())
	if err != nil {
		return nil //nolint:nilerr // The test framework already reports destroy failures.
	}
	for _, rs := range state.RootModule().Resources {
		if rs.Type != "unifi_bgp" {
			continue
		}
		stored, err := client.GetBGPConfig(context.Background(), testAccDeviceSite())
		if err != nil {
			continue // nothing stored is a destroyed config
		}
		if stored.ID == rs.Primary.ID {
			return fmt.Errorf("unifi_bgp %s still exists on site %q", rs.Primary.ID, testAccDeviceSite())
		}
	}
	return nil
}

func TestBGPCapableGatewayAdopted(t *testing.T) {
	gateway := func(fields map[string]any) map[string]any {
		doc := map[string]any{"name": "gw", "mac": "aa:bb:cc:00:00:01", "model": "UXGENT", "type": "uxg", "adopted": true}
		for k, v := range fields {
			doc[k] = v
		}
		return doc
	}
	const withBGP = float64(bgpUdapiCapability | 1<<3)
	const withoutBGP = float64(1<<21 | 1<<23)
	tests := []struct {
		name    string
		devices []map[string]any
		want    bool
		wantErr string // a substring of the error, "" for none
	}{
		{"no devices", nil, false, ""},
		{"bit set", []map[string]any{gateway(map[string]any{"udapi_version": "1.2.3", "udapi_caps": withBGP})}, true, ""},
		{"bit set, caps as a string", []map[string]any{gateway(map[string]any{
			"udapi_version": "1.2.3", "udapi_caps": "4194312",
		})}, true, ""},
		{"bit clear", []map[string]any{gateway(map[string]any{"udapi_version": "1.2.3", "udapi_caps": withoutBGP})}, false, ""},
		{"not adopted", []map[string]any{gateway(map[string]any{
			"adopted": false, "udapi_version": "1.2.3", "udapi_caps": withBGP,
		})}, false, ""},
		{"no udapi fields at all", []map[string]any{gateway(nil)}, false, ""},
		{
			"udapi_caps missing",
			[]map[string]any{gateway(map[string]any{"udapi_version": "1.2.3"})},
			false, "aa:bb:cc:00:00:01, model UXGENT, type uxg) reports udapi_version but no udapi_caps",
		},
		// The fixture's emulated UXGENT: caps, no version.
		{"udapi_version missing, bit set", []map[string]any{gateway(map[string]any{"udapi_caps": withBGP})}, true, ""},
		{"udapi_version missing, bit clear", []map[string]any{gateway(map[string]any{"udapi_caps": withoutBGP})}, false, ""},
		{"udapi_version empty, bit set", []map[string]any{gateway(map[string]any{"udapi_version": "", "udapi_caps": withBGP})}, true, ""},
		{"udapi_caps not a number", []map[string]any{gateway(map[string]any{
			"udapi_version": "1.2.3", "udapi_caps": true,
		})}, false, "udapi_caps is bool"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := bgpCapableGatewayAdopted(tt.devices)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("bgpCapableGatewayAdopted = %t, want %t", got, tt.want)
			}
		})
	}
}

const testAccBGPConfigStructured = `
resource "unifi_bgp" "test" {
	description = "BGP"
	enabled     = true

	asn       = 65000
	router_id = "10.0.0.1"

	peers = [
		{
			name        = "CILIUM"
			remote_as   = 65001
			description = "Cilium peer group"
			networks    = ["10.1.40.0/26", "fd00:10::/64"]
		},
	]
}
`

func TestNewBGPResource(t *testing.T) {
	r := NewBGPResource()
	if r == nil {
		t.Fatal("NewBGPResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
	if _, ok := r.(fwresource.ResourceWithIdentity); !ok {
		t.Error("expected ResourceWithIdentity interface")
	}
}

func Test_bgpPeersAttrTypes(t *testing.T) {
	want := map[string]attr.Type{
		"name":        types.StringType,
		"remote_as":   types.Int64Type,
		"description": types.StringType,
		"networks":    types.ListType{ElemType: types.StringType},
	}
	if !reflect.DeepEqual(bgpPeersAttrTypes, want) {
		t.Errorf("bgpPeersAttrTypes = %v, want %v", bgpPeersAttrTypes, want)
	}
}

func Test_bgpResource_Schema(t *testing.T) {
	resp := &fwresource.SchemaResponse{}
	newBGPKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	s := resp.Schema

	expectedAttrs := []string{
		"id",
		"site",
		"enabled",
		"config",
		"asn",
		"router_id",
		"peers",
		"upload_file_name",
		"description",
		"timeouts",
	}
	for _, name := range expectedAttrs {
		if _, ok := s.Attributes[name]; !ok {
			t.Errorf("missing attribute %q", name)
		}
	}

	idAttr, ok := s.Attributes["id"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("attribute is not a schema.StringAttribute")
	}
	if !idAttr.Computed {
		t.Error("id should be Computed")
	}

	configAttr, ok := s.Attributes["config"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("attribute is not a schema.StringAttribute")
	}
	if !configAttr.Optional || !configAttr.Computed {
		t.Error("config should be Optional and Computed")
	}

	asnAttr, ok := s.Attributes["asn"].(schema.Int64Attribute)
	if !ok {
		t.Fatalf("attribute is not a schema.Int64Attribute")
	}
	if !asnAttr.Optional {
		t.Error("asn should be Optional")
	}

	enabledAttr, ok := s.Attributes["enabled"].(schema.BoolAttribute)
	if !ok {
		t.Fatalf("attribute is not a schema.BoolAttribute")
	}
	if !enabledAttr.Optional || !enabledAttr.Computed {
		t.Error("enabled should be Optional and Computed")
	}

	if _, ok := s.Attributes["peers"].(schema.ListNestedAttribute); !ok {
		t.Error("peers should be ListNestedAttribute")
	}
}

func Test_bgpSpec_ApplyPlanToState(t *testing.T) {
	spec := bgpKitSpec()
	tests := []struct {
		name  string
		plan  *bgpKitModel
		state *bgpKitModel
		check func(t *testing.T, state *bgpKitModel)
	}{
		{
			name: "plan values override state",
			plan: &bgpKitModel{
				Enabled:  types.BoolValue(true),
				Config:   types.StringValue("new config"),
				ASN:      types.Int64Value(65001),
				RouterID: types.StringValue("10.0.0.2"),
				Peers: types.ListNull(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringValue("new.conf"),
				Description:    types.StringValue("new desc"),
			},
			state: &bgpKitModel{
				ID:       types.StringValue("existing-id"),
				Enabled:  types.BoolValue(false),
				Config:   types.StringValue("old config"),
				ASN:      types.Int64Value(65000),
				RouterID: types.StringValue("10.0.0.1"),
				Peers: types.ListNull(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringValue("old.conf"),
				Description:    types.StringValue("old desc"),
			},
			check: func(t *testing.T, state *bgpKitModel) {
				if state.ID.ValueString() != "existing-id" {
					t.Error("ID should be preserved from state")
				}
				if !state.Enabled.ValueBool() {
					t.Error("Enabled should be updated to true")
				}
				if state.Config.ValueString() != "new config" {
					t.Error("Config should be updated")
				}
				if state.ASN.ValueInt64() != 65001 {
					t.Error("ASN should be updated")
				}
				if state.RouterID.ValueString() != "10.0.0.2" {
					t.Error("RouterID should be updated")
				}
				if state.UploadFileName.ValueString() != "new.conf" {
					t.Error("UploadFileName should be updated")
				}
				if state.Description.ValueString() != "new desc" {
					t.Error("Description should be updated")
				}
			},
		},
		{
			name: "null plan values preserve state",
			plan: &bgpKitModel{
				Enabled:  types.BoolNull(),
				Config:   types.StringNull(),
				ASN:      types.Int64Null(),
				RouterID: types.StringNull(),
				Peers: types.ListNull(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringNull(),
				Description:    types.StringNull(),
			},
			state: &bgpKitModel{
				ID:       types.StringValue("keep-id"),
				Enabled:  types.BoolValue(true),
				Config:   types.StringValue("keep config"),
				ASN:      types.Int64Value(65000),
				RouterID: types.StringValue("10.0.0.1"),
				Peers: types.ListNull(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringValue("keep.conf"),
				Description:    types.StringValue("keep desc"),
			},
			check: func(t *testing.T, state *bgpKitModel) {
				if state.Enabled.ValueBool() != true {
					t.Error("Enabled should be preserved")
				}
				if state.Config.ValueString() != "keep config" {
					t.Error("Config should be preserved")
				}
				if state.ASN.ValueInt64() != 65000 {
					t.Error("ASN should be preserved")
				}
			},
		},
		{
			name: "unknown plan values preserve state",
			plan: &bgpKitModel{
				Enabled:  types.BoolUnknown(),
				Config:   types.StringUnknown(),
				ASN:      types.Int64Unknown(),
				RouterID: types.StringUnknown(),
				Peers: types.ListUnknown(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringUnknown(),
				Description:    types.StringUnknown(),
			},
			state: &bgpKitModel{
				Enabled:  types.BoolValue(false),
				Config:   types.StringValue("kept"),
				ASN:      types.Int64Value(65002),
				RouterID: types.StringValue("1.2.3.4"),
				Peers: types.ListNull(
					types.ObjectType{AttrTypes: bgpPeersAttrTypes},
				),
				UploadFileName: types.StringValue("kept.conf"),
				Description:    types.StringValue("kept desc"),
			},
			check: func(t *testing.T, state *bgpKitModel) {
				if state.Config.ValueString() != "kept" {
					t.Error("Config should be preserved when plan is unknown")
				}
				if state.ASN.ValueInt64() != 65002 {
					t.Error("ASN should be preserved when plan is unknown")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec.ApplyPlanToState(tt.plan, tt.state)
			tt.check(t, tt.state)
		})
	}
}

// helper to build a peers list for testing.
func testBuildPeersList(t *testing.T, peers []bgpPeersModel) types.List {
	t.Helper()
	peerAttrTypes := bgpPeersAttrTypes
	objType := types.ObjectType{AttrTypes: peerAttrTypes}

	vals := make([]attr.Value, len(peers))
	for i, p := range peers {
		netVal := types.ListNull(types.StringType)
		if !p.Networks.IsNull() {
			netVal = p.Networks
		}
		vals[i] = types.ObjectValueMust(peerAttrTypes, map[string]attr.Value{
			"name":        p.Name,
			"remote_as":   p.RemoteAS,
			"description": p.Description,
			"networks":    netVal,
		})
	}
	return types.ListValueMust(objType, vals)
}

func Test_bgp_renderFRRConfig(t *testing.T) {
	ctx := context.Background()

	networksList := types.ListValueMust(types.StringType, []attr.Value{
		types.StringValue("10.1.40.0/26"),
		types.StringValue("fd00:10::/64"),
	})

	peersList := testBuildPeersList(t, []bgpPeersModel{
		{
			Name:        types.StringValue("CILIUM"),
			RemoteAS:    types.Int64Value(65001),
			Description: types.StringValue("Cilium peer group"),
			Networks:    networksList,
		},
	})

	tests := []struct {
		name      string
		model     *bgpKitModel
		wantSubs  []string
		wantDiags bool
	}{
		{
			name: "single peer with networks and description",
			model: &bgpKitModel{
				ASN:      types.Int64Value(65000),
				RouterID: types.StringValue("10.0.0.1"),
				Peers:    peersList,
			},
			wantSubs: []string{
				"router bgp 65000",
				"bgp router-id 10.0.0.1",
				"neighbor CILIUM peer-group",
				"neighbor CILIUM remote-as 65001",
				"neighbor CILIUM description Cilium peer group",
				"bgp listen range 10.1.40.0/26 peer-group CILIUM",
				"bgp listen range fd00:10::/64 peer-group CILIUM",
				"route-map CILIUM-IN permit 10",
				"route-map CILIUM-OUT permit 10",
				"route-map CILIUM-IN-V6 permit 10",
				"route-map CILIUM-OUT-V6 permit 10",
				"line vty",
			},
			wantDiags: false,
		},
		{
			name: "peer without description",
			model: &bgpKitModel{
				ASN:      types.Int64Value(65100),
				RouterID: types.StringValue("192.168.1.1"),
				Peers: testBuildPeersList(t, []bgpPeersModel{
					{
						Name:        types.StringValue("UPSTREAM"),
						RemoteAS:    types.Int64Value(65200),
						Description: types.StringValue(""),
						Networks:    types.ListNull(types.StringType),
					},
				}),
			},
			wantSubs: []string{
				"router bgp 65100",
				"bgp router-id 192.168.1.1",
				"neighbor UPSTREAM peer-group",
				"neighbor UPSTREAM remote-as 65200",
			},
			wantDiags: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotDiags := renderFRRConfig(ctx, tt.model)
			if tt.wantDiags && !gotDiags.HasError() {
				t.Error("expected diagnostics errors")
			}
			if !tt.wantDiags && gotDiags.HasError() {
				t.Errorf("unexpected diagnostics: %v", gotDiags)
			}
			for _, sub := range tt.wantSubs {
				if !strings.Contains(got, sub) {
					t.Errorf("rendered config missing %q\ngot:\n%s", sub, got)
				}
			}
		})
	}
}

// bgpModelToSDK composes the write path the kit runs: ToSDK builds the
// object from the model, then bgpBeforeSend renders frr_bgpd_config over it
// when the structured attributes are in use.
func bgpModelToSDK(
	ctx context.Context,
	t *testing.T,
	model *bgpKitModel,
) (*unifi.BGPConfig, bool) {
	t.Helper()
	spec := bgpKitSpec()
	sdk, diags := spec.ToSDK(ctx, model)
	diags.Append(bgpBeforeSend(ctx, model, model, bgpKitModel{}, sdk, nil)...)
	return sdk, diags.HasError()
}

func Test_bgp_modelToSDK(t *testing.T) {
	ctx := context.Background()
	peerObjType := types.ObjectType{AttrTypes: bgpPeersAttrTypes}

	t.Run("raw config mode", func(t *testing.T) {
		got, errored := bgpModelToSDK(ctx, t, &bgpKitModel{
			Enabled:        types.BoolValue(true),
			Config:         types.StringValue("router bgp 65001"),
			ASN:            types.Int64Null(),
			RouterID:       types.StringNull(),
			Peers:          types.ListNull(peerObjType),
			UploadFileName: types.StringValue("frr.conf"),
			Description:    types.StringValue("BGP Config"),
		})
		if errored {
			t.Fatal("unexpected diagnostics")
		}
		want := &unifi.BGPConfig{
			Enabled:          true,
			Config:           "router bgp 65001",
			UploadedFileName: "frr.conf",
			Description:      "BGP Config",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("modelToSDK = %+v, want %+v", got, want)
		}
	})

	t.Run("structured mode renders template", func(t *testing.T) {
		got, errored := bgpModelToSDK(ctx, t, &bgpKitModel{
			Enabled:  types.BoolValue(true),
			Config:   types.StringNull(),
			ASN:      types.Int64Value(65000),
			RouterID: types.StringValue("10.0.0.1"),
			Peers: testBuildPeersList(t, []bgpPeersModel{
				{
					Name:        types.StringValue("TEST"),
					RemoteAS:    types.Int64Value(65001),
					Description: types.StringValue(""),
					Networks:    types.ListNull(types.StringType),
				},
			}),
			UploadFileName: types.StringValue("frr.conf"),
			Description:    types.StringValue("BGP"),
		})
		if errored {
			t.Fatal("unexpected diagnostics")
		}
		if !strings.Contains(got.Config, "router bgp 65000") {
			t.Errorf(
				"expected rendered config to contain 'router bgp 65000', got %q",
				got.Config,
			)
		}
		if got.Enabled != true {
			t.Error("expected Enabled=true")
		}
		if got.UploadedFileName != "frr.conf" {
			t.Errorf("expected UploadedFileName=frr.conf, got %q", got.UploadedFileName)
		}
	})
}

func Test_bgp_ToModel(t *testing.T) {
	ctx := context.Background()
	spec := bgpKitSpec()

	tests := []struct {
		name      string
		bgpConfig *unifi.BGPConfig
		model     *bgpKitModel
		site      string
		check     func(t *testing.T, m *bgpKitModel)
	}{
		{
			name: "populates all fields from API",
			bgpConfig: &unifi.BGPConfig{
				ID:               "bgp-123",
				Enabled:          true,
				Config:           "router bgp 65000",
				UploadedFileName: "frr.conf",
				Description:      "My BGP",
			},
			model: &bgpKitModel{},
			site:  "default",
			check: func(t *testing.T, m *bgpKitModel) {
				if m.ID.ValueString() != "bgp-123" {
					t.Errorf("ID = %q, want bgp-123", m.ID.ValueString())
				}
				if m.Site.ValueString() != "default" {
					t.Errorf("Site = %q, want default", m.Site.ValueString())
				}
				if !m.Enabled.ValueBool() {
					t.Error("Enabled should be true")
				}
				if m.Config.ValueString() != "router bgp 65000" {
					t.Errorf("Config = %q", m.Config.ValueString())
				}
				if m.UploadFileName.ValueString() != "frr.conf" {
					t.Errorf("UploadFileName = %q", m.UploadFileName.ValueString())
				}
				if m.Description.ValueString() != "My BGP" {
					t.Errorf("Description = %q", m.Description.ValueString())
				}
			},
		},
		{
			// The hand-written mapper nulled empty strings here. The kit
			// keeps them: config, description and upload_file_name are
			// Optional+Computed, and the elide rule
			// (TestEveryDescriptorAgreesWithItsSchemaAndItsSDK) says an
			// Optional+Computed zero is a value the practitioner could have
			// written, not an absence.
			name: "empty strings are kept, not nulled",
			bgpConfig: &unifi.BGPConfig{
				ID:               "bgp-456",
				Enabled:          false,
				Config:           "",
				UploadedFileName: "",
				Description:      "",
			},
			model: &bgpKitModel{},
			site:  "site1",
			check: func(t *testing.T, m *bgpKitModel) {
				if m.Config.IsNull() || m.Config.ValueString() != "" {
					t.Error("Config should be the empty string, kept as a value")
				}
				if m.UploadFileName.IsNull() || m.UploadFileName.ValueString() != "" {
					t.Error("UploadFileName should be the empty string, kept as a value")
				}
				if m.Description.IsNull() || m.Description.ValueString() != "" {
					t.Error("Description should be the empty string, kept as a value")
				}
				if m.Enabled.ValueBool() != false {
					t.Error("Enabled should be false")
				}
			},
		},
		{
			name: "preserves existing model fields not set by API",
			bgpConfig: &unifi.BGPConfig{
				ID:      "bgp-789",
				Enabled: true,
				Config:  "rendered",
			},
			model: &bgpKitModel{
				ASN:      types.Int64Value(65000),
				RouterID: types.StringValue("10.0.0.1"),
			},
			site: "default",
			check: func(t *testing.T, m *bgpKitModel) {
				// ASN and RouterID have no Field, so ToModel leaves them alone.
				if m.ASN.ValueInt64() != 65000 {
					t.Error("ASN should be preserved from existing model")
				}
				if m.RouterID.ValueString() != "10.0.0.1" {
					t.Error("RouterID should be preserved from existing model")
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diags := spec.ToModel(ctx, tt.bgpConfig, tt.model, tt.site); diags.HasError() {
				t.Fatalf("ToModel: %v", diags)
			}
			tt.check(t, tt.model)
		})
	}
}

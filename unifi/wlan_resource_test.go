package unifi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

func TestAccWLANFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWLANFrameworkConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_wlan.test", "name", "tfacc-wlan"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "security", "wpapsk"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "passphrase", "passphrase"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "hide_ssid", "false"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "mac_filter.enabled", "true"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "mac_filter.policy", "allow"),
					resource.TestCheckResourceAttr("unifi_wlan.test", "mac_filter.list.#", "1"),
				),
			},
			{
				ResourceName:  "unifi_wlan.test",
				ImportState:   true,
				ImportStateId: "tfacc-wlan",
			},
		},
	})
}

// The name must be the only one on the site: the simulated controller comes with
// a WLAN named wlan1, and an import by name refuses to choose.
func testAccWLANFrameworkConfig_basic() string {
	return `
data "unifi_client_qos_rate" "default" {
	name = "Default"
}

data "unifi_network" "default" {
	name = "Default"
}

resource "unifi_wlan" "test" {
	name          = "tfacc-wlan"
	security      = "wpapsk"
	passphrase    = "passphrase"
	hide_ssid     = false
	user_group_id = data.unifi_client_qos_rate.default.id
	network_id    = data.unifi_network.default.id
	mac_filter = {
		enabled = true
		policy  = "allow"
		list    = ["00:11:22:33:44:55"]
	}
}
`
}

// TestAccWLANFramework_additionalFields verifies that the newly exposed
// security/DTIM/toggle attributes are populated by the read path once a WLAN
// exists, following the same create/check-then-import shape as the basic
// test above.
func TestAccWLANFramework_additionalFields(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWLANFrameworkConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "wpa_mode"),
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "wpa_enc"),
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "dtim_mode"),
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "group_rekey"),
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "iapp_enabled"),
					resource.TestCheckResourceAttrSet("unifi_wlan.test", "mlo_enabled"),
					// No default here deliberately: the controller overrides
					// this in auto mode (why it's Computed), and 0 is a rate a
					// practitioner may legitimately request, so asserting "0"
					// for "the controller said nothing" would assert
					// something the controller never said.
					//
					// The absence of drift is inferred from the schema and has
					// not been observed. This step is what would show it, so a
					// failure here is a finding, not a stale expectation.
					resource.TestCheckNoResourceAttr(
						"unifi_wlan.test",
						"minimum_data_rate_2g_kbps",
					),
					resource.TestCheckNoResourceAttr(
						"unifi_wlan.test",
						"minimum_data_rate_5g_kbps",
					),
				),
			},
			{
				ResourceName:  "unifi_wlan.test",
				ImportState:   true,
				ImportStateId: "tfacc-wlan",
			},
		},
	})
}

func TestNewWLANFrameworkResource(t *testing.T) {
	got := NewWLANFrameworkResource()
	if got == nil {
		t.Fatal("NewWLANFrameworkResource() returned nil")
	}
	// Verify interface compliance
	_ = got
	if _, ok := got.(fwresource.ResourceWithImportState); !ok {
		t.Errorf("does not implement fwresource.ResourceWithImportState")
	}
	if _, ok := got.(fwresource.ResourceWithIdentity); !ok {
		t.Errorf("does not implement fwresource.ResourceWithIdentity")
	}
	if _, ok := got.(fwresource.ResourceWithUpgradeState); !ok {
		t.Errorf("does not implement fwresource.ResourceWithUpgradeState")
	}
}

func TestNewWLANListResource(t *testing.T) {
	got := NewWLANListResource()
	if got == nil {
		t.Fatal("NewWLANListResource() returned nil")
	}
	_ = got
	if _, ok := got.(fwlist.ListResourceWithConfigure); !ok {
		t.Errorf("does not implement fwlist.ListResourceWithConfigure")
	}
}

func Test_wlanPrivatePresharedKeysAttrTypes(t *testing.T) {
	want := map[string]attr.Type{
		"network_id": types.StringType,
		"password":   types.StringType,
	}
	if !reflect.DeepEqual(wlanPrivatePresharedKeysAttrTypes, want) {
		t.Errorf("wlanPrivatePresharedKeysAttrTypes = %v, want %v", wlanPrivatePresharedKeysAttrTypes, want)
	}
}

func Test_wlanFrameworkResource_IdentitySchema(t *testing.T) {
	type args struct {
		in0  context.Context
		in1  fwresource.IdentitySchemaRequest
		resp *fwresource.IdentitySchemaResponse
	}
	tests := []struct {
		name string
		r    *wlanFrameworkResource
		args args
	}{
		{
			name: "does not panic",
			r:    &wlanFrameworkResource{},
			args: args{
				in0:  context.Background(),
				in1:  fwresource.IdentitySchemaRequest{},
				resp: &fwresource.IdentitySchemaResponse{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.r.IdentitySchema(tt.args.in0, tt.args.in1, tt.args.resp)
			if tt.args.resp.Diagnostics.HasError() {
				t.Fatalf("IdentitySchema() diagnostics: %v", tt.args.resp.Diagnostics.Errors())
			}
			if len(tt.args.resp.IdentitySchema.Attributes) == 0 {
				t.Fatal("IdentitySchema() returned no attributes")
			}
		})
	}
}

// Fields the controller assigns on its own must be Computed so a
// controller-supplied value doesn't trip "inconsistent result after apply".
func Test_wlanFrameworkResource_Schema_computedControllerFields(t *testing.T) {
	resp := &fwresource.SchemaResponse{}
	(&wlanFrameworkResource{}).Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	for _, key := range []string{
		"minimum_data_rate_2g_kbps",
		"minimum_data_rate_5g_kbps",
		"radius_profile_id",
		"bc_filter_list",
		// UniFi Network 10.x replaced unifi_device.radio_table.assisted_roaming_*
		// with these per-WLAN attributes.
		"roaming_assistant_na_enabled",
		"roaming_assistant_na_rssi",
		"roaming_assistant_6e_enabled",
		"roaming_assistant_6e_rssi",
	} {
		attr, ok := resp.Schema.Attributes[key]
		if !ok {
			t.Errorf("Schema missing attribute %q", key)
			continue
		}
		if !attr.IsComputed() {
			t.Errorf("attribute %q must be Computed (controller-managed)", key)
		}
	}
}

// Test_wlanFrameworkResource_Schema_noAssistedRoaming guards against the
// removed unifi_device attributes being reintroduced here under their old
// names. The per-WLAN replacements are spelled roaming_assistant_*.
func Test_wlanFrameworkResource_Schema_noAssistedRoaming(t *testing.T) {
	resp := &fwresource.SchemaResponse{}
	(&wlanFrameworkResource{}).Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	for _, key := range []string{"assisted_roaming_enabled", "assisted_roaming_rssi"} {
		if _, ok := resp.Schema.Attributes[key]; ok {
			t.Errorf("attribute %q should not exist; use roaming_assistant_* instead", key)
		}
	}
}

func Test_wlanFrameworkResource_UpgradeState(t *testing.T) {
	r := newWLANKitResource()
	got := r.UpgradeState(context.Background())
	if got == nil {
		t.Fatal("UpgradeState() returned nil")
	}
	if _, ok := got[0]; !ok {
		t.Error("UpgradeState() missing key 0")
	}
}

func Test_wlanFrameworkResource_planToWLAN(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	plan := wlanKitModel{
		Name:     types.StringValue("test"),
		Security: types.StringValue("wpapsk"),
		MACFilter: types.ObjectNull(map[string]attr.Type{
			"enabled": types.BoolType,
			"list":    types.SetType{ElemType: types.StringType},
			"policy":  types.StringType,
		}),
		PrivatePresharedKeys: types.ListNull(
			types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes},
		),
		APGroupIDs:   types.SetNull(types.StringType),
		WLANBands:    types.SetNull(types.StringType),
		Schedule:     types.ListNull(types.ObjectType{}),
		BcFilterList: types.SetNull(types.StringType),
	}

	got, diags := spec.PatchBody(ctx, &plan, nil)
	if diags.HasError() {
		t.Fatalf("PatchBody() diagnostics: %v", diags)
	}
	if got["name"] != "test" {
		t.Errorf("name = %v, want %q", got["name"], "test")
	}
	if got["security"] != "wpapsk" {
		t.Errorf("security = %v, want %q", got["security"], "wpapsk")
	}
	if schedule, _ := got["schedule_with_duration"].([]any); len(schedule) != 0 || got["schedule_enabled"] != false {
		t.Errorf("schedule = %v enabled %v, want none for an absent schedule",
			got["schedule_with_duration"], got["schedule_enabled"])
	}
}

// The three dtim fields have no default, so an unset one is unknown on create.
// Their validator refuses a zero, so it stays off the wire.
func TestWLANDtimFieldsOmitAnUnknownRatherThanAZero(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	plan := wlanKitModel{
		Name:     types.StringValue("test"),
		Security: types.StringValue("wpapsk"),
		MACFilter: types.ObjectNull(map[string]attr.Type{
			"enabled": types.BoolType,
			"list":    types.SetType{ElemType: types.StringType},
			"policy":  types.StringType,
		}),
		PrivatePresharedKeys: types.ListNull(
			types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes},
		),
		APGroupIDs:   types.SetNull(types.StringType),
		WLANBands:    types.SetNull(types.StringType),
		Schedule:     types.ListNull(types.ObjectType{}),
		BcFilterList: types.SetNull(types.StringType),

		DtimNg: types.Int64Unknown(),
		DtimNa: types.Int64Null(),
		Dtim6E: types.Int64Value(3),
	}

	for name, prior := range map[string]*wlanKitModel{"create": nil, "update": {}} {
		body, diags := spec.PatchBody(ctx, &plan, prior)
		if diags.HasError() {
			t.Fatalf("%s: PatchBody() diagnostics: %v", name, diags)
		}
		for _, wire := range []string{"dtim_ng", "dtim_na"} {
			if value, sent := body[wire]; sent {
				t.Errorf("%s: %s = %v, want it left out for an unknown or null plan value", name, wire, value)
			}
		}
		if body["dtim_6e"] != float64(3) {
			t.Errorf("%s: dtim_6e = %v, want the configured 3", name, body["dtim_6e"])
		}
	}
}

// The controller refuses a zero for either rate with InvalidRate, whatever
// minrate_*_enabled says, so an unset one stays off the wire.
func TestWLANMinrateFieldsOmitAnUnknownRatherThanAZero(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	plan := wlanKitModel{
		Name:     types.StringValue("test"),
		Security: types.StringValue("wpapsk"),
		MACFilter: types.ObjectNull(map[string]attr.Type{
			"enabled": types.BoolType,
			"list":    types.SetType{ElemType: types.StringType},
			"policy":  types.StringType,
		}),
		PrivatePresharedKeys: types.ListNull(
			types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes},
		),
		APGroupIDs:   types.SetNull(types.StringType),
		WLANBands:    types.SetNull(types.StringType),
		Schedule:     types.ListNull(types.ObjectType{}),
		BcFilterList: types.SetNull(types.StringType),

		MinimumDataRate2GKbps: types.Int64Unknown(),
		MinimumDataRate5GKbps: types.Int64Value(6000),
	}

	for name, prior := range map[string]*wlanKitModel{"create": nil, "update": {}} {
		body, diags := spec.PatchBody(ctx, &plan, prior)
		if diags.HasError() {
			t.Fatalf("%s: PatchBody() diagnostics: %v", name, diags)
		}
		if value, sent := body["minrate_ng_data_rate_kbps"]; sent {
			t.Errorf("%s: minrate_ng_data_rate_kbps = %v, want it left out for an unknown", name, value)
		}
		if body["minrate_na_data_rate_kbps"] != float64(6000) {
			t.Errorf("%s: minrate_na_data_rate_kbps = %v, want the configured 6000",
				name, body["minrate_na_data_rate_kbps"])
		}
	}
}

// TestWLANMinimumDataRateFieldsRejectZeroAtPlan pins provider-codegen/policy/wlan.json's
// R2-C Task 10c correction: minimum_data_rate_2g_kbps/minimum_data_rate_5g_kbps's hand
// int64validator.OneOf sets used to list 0 as a legal config value, even though the
// bisection probe in the R2-C Task 10b report proved the controller rejects an explicit
// 0 for either field unconditionally (api.err.InvalidRate, independent of the enabled
// flag or minrate_setting_preference). A 0 must now fail during config validation --
// i.e. at plan, before Apply ever reaches ToSDK -- rather than reaching the controller
// and failing there.
func TestWLANMinimumDataRateFieldsRejectZeroAtPlan(t *testing.T) {
	ctx := context.Background()
	resp := &fwresource.SchemaResponse{}
	(&wlanFrameworkResource{}).Schema(ctx, fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", resp.Diagnostics)
	}

	validateInt64 := func(t *testing.T, key string, value int64) diag.Diagnostics {
		t.Helper()
		attribute, ok := resp.Schema.Attributes[key]
		if !ok {
			t.Fatalf("schema is missing attribute %q", key)
		}
		int64Attribute, ok := attribute.(schema.Int64Attribute)
		if !ok {
			t.Fatalf("attribute %q is a %T, want schema.Int64Attribute", key, attribute)
		}
		var diags diag.Diagnostics
		for _, v := range int64Attribute.Validators {
			validateResp := &validator.Int64Response{}
			v.ValidateInt64(ctx, validator.Int64Request{
				Path:        path.Root(key),
				ConfigValue: types.Int64Value(value),
			}, validateResp)
			diags.Append(validateResp.Diagnostics...)
		}
		return diags
	}

	for _, tt := range []struct {
		key       string
		validRate int64
	}{
		{"minimum_data_rate_2g_kbps", 1000},
		{"minimum_data_rate_5g_kbps", 6000},
	} {
		t.Run(tt.key, func(t *testing.T) {
			if diags := validateInt64(t, tt.key, 0); !diags.HasError() {
				t.Errorf("%s = 0 passed config validation; want a plan-time error, since the "+
					"controller unconditionally rejects an explicit 0 (api.err.InvalidRate)", tt.key)
			}
			// The control: a real, controller-legal rate must still pass, or the
			// assertion above would hold for a validator that rejects everything.
			if diags := validateInt64(t, tt.key, tt.validRate); diags.HasError() {
				t.Errorf("%s = %d failed config validation: %v", tt.key, tt.validRate, diags)
			}
		})
	}
}

func Test_wlanFrameworkResource_wlanToModel(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	wlan := &unifi.WLAN{
		ID:       "wlan-123",
		Name:     new("test-wlan"),
		Security: new("wpapsk"),
	}
	var model wlanKitModel
	diags := spec.ToModel(ctx, wlan, &model, "default")
	if diags.HasError() {
		t.Fatalf("ToModel() diagnostics: %v", diags)
	}
	if model.ID.ValueString() != "wlan-123" {
		t.Errorf("ID = %q, want %q", model.ID.ValueString(), "wlan-123")
	}
	if model.Name.ValueString() != "test-wlan" {
		t.Errorf("Name = %q, want %q", model.Name.ValueString(), "test-wlan")
	}
	if model.Site.ValueString() != "default" {
		t.Errorf("Site = %q, want %q", model.Site.ValueString(), "default")
	}
	if model.Security.ValueString() != "wpapsk" {
		t.Errorf("Security = %q, want %q", model.Security.ValueString(), "wpapsk")
	}
}

func Test_wlanFrameworkResource_ListResourceConfigSchema(t *testing.T) {
	r := newWLANKitResource()
	resp := &fwlist.ListResourceSchemaResponse{}
	r.ListResourceConfigSchema(context.Background(), fwlist.ListResourceSchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("ListResourceConfigSchema() diagnostics: %v", resp.Diagnostics.Errors())
	}
	if len(resp.Schema.Attributes) == 0 {
		t.Fatal("ListResourceConfigSchema() returned no attributes")
	}
}

// TestWLANPrivatePresharedKeys_roundTrip exercises the private pre-shared
// key (PPSK) mapping: a plan carrying PPSK entries must be translated to
// the go-unifi WLAN struct (Spec.ToSDK) and back into the resource model
// (Spec.ToModel) without losing the per-key network binding or password.
func TestWLANPrivatePresharedKeys_roundTrip(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	ppskType := types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes}
	ppskList, d := types.ListValueFrom(ctx, ppskType, []wlanPrivatePresharedKeysModel{
		{NetworkID: types.StringValue("net-a"), Password: types.StringValue("secretpass1")},
		{NetworkID: types.StringValue(""), Password: types.StringValue("secretpass2")},
	})
	if d.HasError() {
		t.Fatalf("building PPSK list: %v", d)
	}

	plan := wlanKitModel{
		Name:                        types.StringValue("ppsk-wlan"),
		Security:                    types.StringValue("wpapsk"),
		PrivatePresharedKeysEnabled: types.BoolValue(true),
		PrivatePresharedKeys:        ppskList,
	}

	// plan -> API
	body, diags := spec.PatchBody(ctx, &plan, nil)
	if diags.HasError() {
		t.Fatalf("PatchBody: %v", diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	wlan := &unifi.WLAN{}
	if err := json.Unmarshal(raw, wlan); err != nil {
		t.Fatal(err)
	}
	if !util.OrZero(wlan.PrivatePresharedKeysEnabled) {
		t.Errorf("PrivatePresharedKeysEnabled = false, want true")
	}
	if got := len(wlan.PrivatePresharedKeys); got != 2 {
		t.Fatalf("PrivatePresharedKeys len = %d, want 2", got)
	}
	if util.OrZero(wlan.PrivatePresharedKeys[0].NetworkID) != "net-a" ||
		util.OrZero(wlan.PrivatePresharedKeys[0].Password) != "secretpass1" {
		t.Errorf("PPSK[0] = %+v, want {net-a secretpass1}", wlan.PrivatePresharedKeys[0])
	}
	if util.OrZero(wlan.PrivatePresharedKeys[1].NetworkID) != "" ||
		util.OrZero(wlan.PrivatePresharedKeys[1].Password) != "secretpass2" {
		t.Errorf("PPSK[1] = %+v, want { secretpass2}", wlan.PrivatePresharedKeys[1])
	}

	// API -> model
	var model wlanKitModel
	if diags := spec.ToModel(ctx, wlan, &model, "default"); diags.HasError() {
		t.Fatalf("wlanToModel: %v", diags)
	}
	if !model.PrivatePresharedKeysEnabled.ValueBool() {
		t.Errorf("model.PrivatePresharedKeysEnabled = false, want true")
	}
	if model.PrivatePresharedKeys.IsNull() {
		t.Fatalf("model.PrivatePresharedKeys is null, want 2 entries")
	}
	var got []wlanPrivatePresharedKeysModel
	if diags := model.PrivatePresharedKeys.ElementsAs(ctx, &got, false); diags.HasError() {
		t.Fatalf("decoding model PPSK: %v", diags)
	}
	if len(got) != 2 {
		t.Fatalf("model PPSK len = %d, want 2", len(got))
	}
	if got[0].NetworkID.ValueString() != "net-a" ||
		got[0].Password.ValueString() != "secretpass1" {
		t.Errorf("model PPSK[0] = %+v, want {net-a secretpass1}", got[0])
	}
}

// TestWLANPrivatePresharedKeys_emptyIsNull verifies that a WLAN without PPSK
// entries reads back as a null list (not an empty list), avoiding spurious
// plan drift for WLANs that don't use private pre-shared keys.
func TestWLANPrivatePresharedKeys_emptyIsNull(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()

	var model wlanKitModel
	if diags := spec.ToModel(ctx, &unifi.WLAN{}, &model, "default"); diags.HasError() {
		t.Fatalf("wlanToModel: %v", diags)
	}
	if model.PrivatePresharedKeysEnabled.ValueBool() {
		t.Errorf("PrivatePresharedKeysEnabled = true, want false")
	}
	if !model.PrivatePresharedKeys.IsNull() {
		t.Errorf("PrivatePresharedKeys = %v, want null", model.PrivatePresharedKeys)
	}
}

// A refresh has no plan to fall back on the way Create and Update do: if
// UniFi returns the same PPSK bindings in another order, or omits a
// password UniFi is redacting rather than clearing, ToModel's plain decode
// would replace the configured state and manufacture drift.
// wlanPrivatePresharedKeysState is called from wlanAfterReceive rather than
// from ToModel because ToModel has no argument for what state used to hold.
func TestWLANPrivatePresharedKeys_preservesStateForPartialResponse(t *testing.T) {
	ctx := context.Background()
	ppskType := types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes}
	prior, diags := types.ListValueFrom(ctx, ppskType, []wlanPrivatePresharedKeysModel{
		{NetworkID: types.StringValue("net-a"), Password: types.StringValue("secretpass1")},
		{NetworkID: types.StringValue("net-b"), Password: types.StringValue("secretpass2")},
	})
	if diags.HasError() {
		t.Fatalf("building prior PPSK list: %v", diags)
	}

	for name, keys := range map[string][]unifi.WLANPrivatePresharedKeys{
		"passwords omitted and list reordered": {
			{NetworkID: new("net-b")},
			{NetworkID: new("net-a")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			wlan := &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys:        keys,
			}
			got, diags := wlanPrivatePresharedKeysState(ctx, wlan, prior)
			if diags.HasError() {
				t.Fatalf("wlanPrivatePresharedKeysState: %v", diags)
			}
			if !got.Equal(prior) {
				t.Fatalf("PrivatePresharedKeys = %v, want %v", got, prior)
			}
		})
	}
}

func TestWLANPrivatePresharedKeys_usesControllerChanges(t *testing.T) {
	ctx := context.Background()
	ppskType := types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes}
	list := func(keys ...wlanPrivatePresharedKeysModel) types.List {
		value, diags := types.ListValueFrom(ctx, ppskType, keys)
		if diags.HasError() {
			t.Fatalf("building PPSK list: %v", diags)
		}
		return value
	}
	prior := list(
		wlanPrivatePresharedKeysModel{
			NetworkID: types.StringValue("net-a"),
			Password:  types.StringValue("secretpass1"),
		},
	)
	duplicateBindings := list(
		wlanPrivatePresharedKeysModel{
			NetworkID: types.StringValue("net-a"),
			Password:  types.StringValue("secretpass1"),
		},
		wlanPrivatePresharedKeysModel{
			NetworkID: types.StringValue("net-a"),
			Password:  types.StringValue("secretpass2"),
		},
	)

	tests := []struct {
		name  string
		wlan  *unifi.WLAN
		prior types.List
		want  types.List
	}{
		{
			name:  "disabled",
			wlan:  &unifi.WLAN{},
			prior: prior,
			want:  types.ListNull(ppskType),
		},
		{
			name:  "list omitted",
			wlan:  &unifi.WLAN{PrivatePresharedKeysEnabled: new(true)},
			prior: prior,
			want:  types.ListNull(ppskType),
		},
		{
			name: "explicit deletion",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys:        []unifi.WLANPrivatePresharedKeys{},
			},
			prior: prior,
			want:  types.ListNull(ppskType),
		},
		{
			// prior is null (nothing persisted yet), so the response is taken
			// as-is; it happens to carry the same values as the "prior"
			// fixture above, which is what "want" is compared against.
			name: "import",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a"), Password: new("secretpass1")},
				},
			},
			prior: types.ListNull(ppskType),
			want:  prior,
		},
		{
			name: "key added",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a"), Password: new("secretpass1")},
					{NetworkID: new("net-b"), Password: new("secretpass2")},
				},
			},
			prior: prior,
			want: list(
				wlanPrivatePresharedKeysModel{
					NetworkID: types.StringValue("net-a"),
					Password:  types.StringValue("secretpass1"),
				},
				wlanPrivatePresharedKeysModel{
					NetworkID: types.StringValue("net-b"),
					Password:  types.StringValue("secretpass2"),
				},
			),
		},
		{
			name: "binding changed",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-b"), Password: new("secretpass1")},
				},
			},
			prior: prior,
			want: list(wlanPrivatePresharedKeysModel{
				NetworkID: types.StringValue("net-b"),
				Password:  types.StringValue("secretpass1"),
			}),
		},
		{
			name: "binding changed without password",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-b")},
				},
			},
			prior: prior,
			want: list(wlanPrivatePresharedKeysModel{
				NetworkID: types.StringValue("net-b"),
				Password:  types.StringValue(""),
			}),
		},
		{
			name: "password changed",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a"), Password: new("changedpass1")},
				},
			},
			prior: prior,
			want: list(wlanPrivatePresharedKeysModel{
				NetworkID: types.StringValue("net-a"),
				Password:  types.StringValue("changedpass1"),
			}),
		},
		{
			name: "matching response",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a"), Password: new("secretpass1")},
				},
			},
			prior: prior,
			want:  prior,
		},
		{
			name: "duplicate bindings match once",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a")},
					{NetworkID: new("net-a"), Password: new("secretpass1")},
				},
			},
			prior: duplicateBindings,
			want:  duplicateBindings,
		},
		{
			name: "duplicate binding replaced",
			wlan: &unifi.WLAN{
				PrivatePresharedKeysEnabled: new(true),
				PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
					{NetworkID: new("net-a")},
					{NetworkID: new("net-a"), Password: new("changedpass1")},
				},
			},
			prior: duplicateBindings,
			want: list(
				wlanPrivatePresharedKeysModel{
					NetworkID: types.StringValue("net-a"),
					Password:  types.StringValue(""),
				},
				wlanPrivatePresharedKeysModel{
					NetworkID: types.StringValue("net-a"),
					Password:  types.StringValue("changedpass1"),
				},
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, diags := wlanPrivatePresharedKeysState(ctx, test.wlan, test.prior)
			if diags.HasError() {
				t.Fatalf("wlanPrivatePresharedKeysState: %v", diags)
			}
			if !got.Equal(test.want) {
				t.Fatalf("wlanPrivatePresharedKeysState = %v, want %v", got, test.want)
			}
		})
	}
}

func TestWLANPrivatePresharedKeys_rejectsInvalidPriorState(t *testing.T) {
	_, diags := wlanPrivatePresharedKeysState(
		context.Background(),
		&unifi.WLAN{
			PrivatePresharedKeysEnabled: new(true),
			PrivatePresharedKeys: []unifi.WLANPrivatePresharedKeys{
				{NetworkID: new("net-a"), Password: new("secretpass1")},
			},
		},
		types.ListValueMust(types.StringType, []attr.Value{types.StringValue("invalid")}),
	)
	if !diags.HasError() {
		t.Fatal("wlanPrivatePresharedKeysState accepted invalid prior state")
	}
}

// When enhanced_iot is enabled the controller forces iapp_enabled,
// wpa3_support, wpa3_transition, pmf_mode and dtim_ng, so the provider pins
// them in the plan to avoid an inconsistent-result error. When enhanced_iot
// is false it must be a no-op.
func TestApplyEnhancedIotOverrides(t *testing.T) {
	t.Run("enhanced_iot true forces the controller-managed fields", func(t *testing.T) {
		m := &wlanKitModel{
			EnhancedIot:    types.BoolValue(true),
			IappEnabled:    types.BoolValue(false),
			WPA3Support:    types.BoolValue(true),
			WPA3Transition: types.BoolValue(true),
			PMFMode:        types.StringValue("optional"),
			DtimNg:         types.Int64Value(3),
		}
		if !applyEnhancedIotOverrides(m) {
			t.Fatal("expected overrides to be applied")
		}
		if !m.IappEnabled.ValueBool() {
			t.Errorf("iapp_enabled = %v, want true", m.IappEnabled.ValueBool())
		}
		if m.WPA3Support.ValueBool() {
			t.Errorf("wpa3_support = %v, want false", m.WPA3Support.ValueBool())
		}
		if m.WPA3Transition.ValueBool() {
			t.Errorf("wpa3_transition = %v, want false", m.WPA3Transition.ValueBool())
		}
		if m.PMFMode.ValueString() != "disabled" {
			t.Errorf("pmf_mode = %q, want disabled", m.PMFMode.ValueString())
		}
		if m.DtimNg.ValueInt64() != 1 {
			t.Errorf("dtim_ng = %d, want 1", m.DtimNg.ValueInt64())
		}
	})

	t.Run("enhanced_iot false is a no-op", func(t *testing.T) {
		m := &wlanKitModel{
			EnhancedIot: types.BoolValue(false),
			WPA3Support: types.BoolValue(true),
			PMFMode:     types.StringValue("optional"),
		}
		if applyEnhancedIotOverrides(m) {
			t.Fatal("expected no overrides when enhanced_iot is false")
		}
		if !m.WPA3Support.ValueBool() || m.PMFMode.ValueString() != "optional" {
			t.Errorf("non-IoT fields were modified: wpa3=%v pmf=%q",
				m.WPA3Support.ValueBool(), m.PMFMode.ValueString())
		}
	})
}

// TestWLANMacFilterPolicyStaysOffTheWireWhenUnset covers a WLAN created with
// no mac_filter block. The controller stores "" for its policy, the read
// keeps that as a null member, and the next update plans the block from
// state. Sending mac_filter_policy as "" is what the controller's
// allow|deny validator refuses (api.err.InvalidValue), so an unset policy --
// null from state, or unknown when the block is configured without one --
// must stay off the wire while a configured policy is still written.
func TestWLANMacFilterPolicyStaysOffTheWireWhenUnset(t *testing.T) {
	ctx := context.Background()
	spec := wlanKitSpec()
	macFilter := func(enabled bool, policy types.String) types.Object {
		object, diags := types.ObjectValue(wlanMacFilterModel{}.AttributeTypes(), map[string]attr.Value{
			"enabled": types.BoolValue(enabled),
			"list":    types.SetNull(types.StringType),
			"policy":  policy,
		})
		if diags.HasError() {
			t.Fatalf("building mac_filter: %v", diags)
		}
		return object
	}
	plan := func(policy types.String) wlanKitModel {
		return wlanKitModel{
			Name:      types.StringValue("test"),
			Security:  types.StringValue("wpapsk"),
			MACFilter: macFilter(false, policy),
			PrivatePresharedKeys: types.ListNull(
				types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes},
			),
			APGroupIDs:   types.SetNull(types.StringType),
			WLANBands:    types.SetNull(types.StringType),
			Schedule:     types.ListNull(types.ObjectType{}),
			BcFilterList: types.SetNull(types.StringType),
		}
	}

	for name, policy := range map[string]types.String{
		"null":    types.StringNull(),
		"unknown": types.StringUnknown(),
	} {
		t.Run(name, func(t *testing.T) {
			model := plan(policy)
			prior := plan(types.StringNull())
			prior.MACFilter = macFilter(true, types.StringNull())
			body, diags := spec.PatchBody(ctx, &model, &prior)
			if diags.HasError() {
				t.Fatalf("PatchBody() diagnostics: %v", diags)
			}
			if policy, sent := body["mac_filter_policy"]; sent {
				t.Errorf("mac_filter_policy = %q is sent when the policy is %s, and the "+
					"controller refuses it", policy, name)
			}
			// The rest of the block still travels, or this would pass for a
			// field that dropped out entirely.
			if _, sent := body["mac_filter_enabled"]; !sent {
				t.Error("mac_filter_enabled is missing from the update")
			}
		})
	}

	// The control: a configured policy is written.
	model, prior := plan(types.StringValue("allow")), plan(types.StringNull())
	body, diags := spec.PatchBody(ctx, &model, &prior)
	if diags.HasError() || body["mac_filter_policy"] != "allow" {
		t.Errorf("mac_filter_policy = %v (%v), want the configured allow", body["mac_filter_policy"], diags)
	}
}

func TestWLANPassphraseWORotation(t *testing.T) {
	ctx := context.Background()
	schemaResp := &fwresource.SchemaResponse{}
	r := newWLANKitResource()
	r.Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	if _, ok := schemaResp.Schema.Attributes["passphrase_wo_version"].(schema.Int64Attribute); !ok {
		t.Fatalf("schema missing passphrase_wo_version Int64Attribute")
	}

	// End-to-end Update: rotating passphrase_wo via passphrase_wo_version sends
	// x_passphrase, keeps passphrase/passphrase_wo null in state, and drops
	// x_passphrase when neither passphrase nor passphrase_wo is configured.
	var lastPut map[string]any
	stored := map[string]any{
		"_id": "w1", "name": "home", "security": "wpapsk", "x_passphrase": "old-secret",
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(req.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"meta":{"server_version":"10.4.57"}}`))
		case strings.Contains(req.URL.Path, "/apgroups"):
			_, _ = w.Write([]byte(`[]`))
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

	makeState := func(security string, wo, ver any) tfsdk.State {
		s := tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		}
		for k, v := range map[string]any{
			"id":                    types.StringValue("w1"),
			"site":                  types.StringValue("default"),
			"name":                  types.StringValue("home"),
			"security":              types.StringValue(security),
			"passphrase":            types.StringNull(),
			"passphrase_wo":         wo,
			"passphrase_wo_version": ver,
		} {
			if d := s.SetAttribute(ctx, path.Root(k), v); d.HasError() {
				t.Fatalf("set %s: %v", k, d)
			}
		}
		return s
	}

	prior := makeState("wpapsk", types.StringNull(), types.Int64Value(1))
	planState := makeState("wpapsk", types.StringNull(), types.Int64Value(2))
	cfgState := makeState("wpapsk", types.StringValue("rotated-secret"), types.Int64Value(2))
	updResp := &fwresource.UpdateResponse{State: prior, Identity: &identity}
	r.Update(ctx, fwresource.UpdateRequest{
		State:  prior,
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: planState.Raw},
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfgState.Raw},
	}, updResp)
	if updResp.Diagnostics.HasError() {
		t.Fatalf("Update(passphrase_wo rotation): %v", updResp.Diagnostics)
	}
	if got, _ := lastPut["x_passphrase"].(string); got != "rotated-secret" {
		t.Errorf("PUT x_passphrase = %q, want %q (body=%v)", got, "rotated-secret", lastPut)
	}
	var gotPass, gotWO types.String
	var gotVer types.Int64
	_ = updResp.State.GetAttribute(ctx, path.Root("passphrase"), &gotPass)
	_ = updResp.State.GetAttribute(ctx, path.Root("passphrase_wo"), &gotWO)
	_ = updResp.State.GetAttribute(ctx, path.Root("passphrase_wo_version"), &gotVer)
	if !gotPass.IsNull() || !gotWO.IsNull() || gotVer.ValueInt64() != 2 {
		t.Errorf("post-rotation state passphrase=%v wo=%v version=%v, want null/null/2", gotPass, gotWO, gotVer)
	}

	// Open WLAN with neither passphrase nor passphrase_wo must not send x_passphrase.
	lastPut = nil
	openPrior := makeState("open", types.StringNull(), types.Int64Null())
	openPlan := makeState("open", types.StringNull(), types.Int64Null())
	openCfg := makeState("open", types.StringNull(), types.Int64Null())
	openResp := &fwresource.UpdateResponse{State: openPrior, Identity: &identity}
	r.Update(ctx, fwresource.UpdateRequest{
		State:  openPrior,
		Plan:   tfsdk.Plan{Schema: schemaResp.Schema, Raw: openPlan.Raw},
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: openCfg.Raw},
	}, openResp)
	if openResp.Diagnostics.HasError() {
		t.Fatalf("Update(open WLAN): %v", openResp.Diagnostics)
	}
	if _, sent := lastPut["x_passphrase"]; sent {
		t.Errorf("open WLAN update sent x_passphrase: %v", lastPut)
	}
}

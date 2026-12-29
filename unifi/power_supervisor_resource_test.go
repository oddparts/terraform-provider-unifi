package unifi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

func TestAccPowerSupervisorList_emptyOrSeeded(t *testing.T) {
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
list "unifi_power_supervisor" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_power_supervisor.test", 0),
			},
		}},
	})
}

// powerSupervisorTestToSDK is the object a create sends for model.
func powerSupervisorTestToSDK(
	t *testing.T, model *powerSupervisorKitModel,
) *unifi.PowerSupervisor {
	t.Helper()
	body, diags := powerSupervisorKitSpec().PatchBody(context.Background(), model, nil)
	if diags.HasError() {
		t.Fatal(diags)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	sdk := &unifi.PowerSupervisor{}
	if err := json.Unmarshal(raw, sdk); err != nil {
		t.Fatal(err)
	}
	return sdk
}

func powerSupervisorTestToModel(
	t *testing.T, sdk *unifi.PowerSupervisor, site string,
) powerSupervisorKitModel {
	t.Helper()
	ctx := context.Background()
	spec := powerSupervisorKitSpec()
	var model powerSupervisorKitModel
	if d := spec.ToModel(ctx, sdk, &model, site); d.HasError() {
		t.Fatalf("ToModel: %v", d)
	}
	return model
}

// TestPowerSupervisorModelRoundTrip covers the model ⇄ go-unifi conversion:
// settings are sent as configured, power_sources are not sent (the
// controller resolves them) but are read back along with the computed fields.
func TestPowerSupervisorModelRoundTrip(t *testing.T) {
	ctx := context.Background()

	model := powerSupervisorKitModel{
		DeviceMAC:         hwtypes.NewMACAddressValue("94:2a:6f:d6:ce:fd"),
		Enabled:           types.BoolValue(true),
		HeartbeatInterval: util.DurationValue(30, time.Second),
		SilenceThreshold:  util.DurationValue(600, time.Second),
		PowerOffDuration:  util.DurationValue(90, time.Second),
	}

	api := powerSupervisorTestToSDK(t, &model)
	if util.OrZero(api.ClientMAC) != "94:2a:6f:d6:ce:fd" {
		t.Errorf("ClientMAC = %q, want the device MAC", util.OrZero(api.ClientMAC))
	}
	if !util.OrZero(api.Enabled) {
		t.Errorf("Enabled = false, want true")
	}
	if util.OrZero(api.Settings.HeartbeatInterval) != 30 || util.OrZero(api.Settings.SilenceThreshold) != 600 ||
		util.OrZero(api.Settings.PowerOffDuration) != 90 {
		t.Errorf("settings not mapped: %+v", api.Settings)
	}
	if api.PowerSources != nil {
		t.Errorf("PowerSources = %v, want them left to the controller", api.PowerSources)
	}

	// Simulate the controller's resting response and read it back.
	resp := &unifi.PowerSupervisor{
		ID:                  "000000000000000000000001",
		ClientMAC:           new("94:2a:6f:d6:ce:fd"),
		Enabled:             new(true),
		ConsecutiveFailures: new(int(2)),
		Settings: unifi.PowerSupervisorSettings{
			HeartbeatInterval: new(int(30)), SilenceThreshold: new(int(600)), PowerOffDuration: new(int(90)),
		},
		PowerSources: []unifi.PowerSupervisorSource{
			{
				ClientPsuIndex:   new(int(1)),
				PowerSourceIndex: new(int(4)),
				PowerSourceMAC:   new("f4:e2:c6:ad:4f:82"),
				PowerSourceType:  new("poe_port"),
			},
		},
	}

	out := powerSupervisorTestToModel(t, resp, "default")
	if out.ID.ValueString() != "000000000000000000000001" {
		t.Errorf("ID = %q", out.ID.ValueString())
	}
	if out.ConsecutiveFailures.ValueInt64() != 2 {
		t.Errorf("ConsecutiveFailures = %d, want 2", out.ConsecutiveFailures.ValueInt64())
	}
	if out.Site.ValueString() != "default" {
		t.Errorf("Site = %q, want default", out.Site.ValueString())
	}

	var sources []struct {
		ClientPsuIndex   int64  `tfsdk:"client_psu_index"`
		PowerSourceIndex int64  `tfsdk:"power_source_index"`
		PowerSourceMAC   string `tfsdk:"power_source_mac"`
		PowerSourceType  string `tfsdk:"power_source_type"`
	}
	if d := out.PowerSources.ElementsAs(ctx, &sources, false); d.HasError() {
		t.Fatalf("reading power_sources: %v", d)
	}
	if len(sources) != 1 || sources[0].PowerSourceMAC != "f4:e2:c6:ad:4f:82" ||
		sources[0].PowerSourceType != "poe_port" || sources[0].PowerSourceIndex != 4 {
		t.Errorf("power_sources not read back correctly: %+v", sources)
	}
}

func TestNewPowerSupervisorResource(t *testing.T) {
	r := NewPowerSupervisorResource()
	if r == nil {
		t.Fatal("NewPowerSupervisorResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
	if _, ok := r.(fwresource.ResourceWithIdentity); !ok {
		t.Error("expected ResourceWithIdentity interface")
	}
	if _, ok := r.(fwresource.ResourceWithUpgradeState); !ok {
		t.Error("expected ResourceWithUpgradeState interface")
	}
}

func TestNewPowerSupervisorListResource(t *testing.T) {
	r := NewPowerSupervisorListResource()
	if r == nil {
		t.Fatal("NewPowerSupervisorListResource() returned nil")
	}
	if _, ok := r.(fwlist.ListResourceWithConfigure); !ok {
		t.Error("expected fwlist.ListResourceWithConfigure interface")
	}
}

func Test_powerSourceAttrTypes(t *testing.T) {
	got := powerSourceAttrTypes()
	want := map[string]attr.Type{
		"client_psu_index":   types.Int64Type,
		"power_source_index": types.Int64Type,
		"power_source_mac":   types.StringType,
		"power_source_type":  types.StringType,
	}
	for k, wantType := range want {
		if gotType, ok := got[k]; !ok {
			t.Errorf("powerSourceAttrTypes() missing key %q", k)
		} else if gotType != wantType {
			t.Errorf("powerSourceAttrTypes()[%q] = %v, want %v", k, gotType, wantType)
		}
	}
}

func Test_powerSupervisorResource_IdentitySchema(t *testing.T) {
	r := newPowerSupervisorKitResource()
	resp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(context.Background(), fwresource.IdentitySchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("IdentitySchema() returned errors: %v", resp.Diagnostics)
	}
	if len(resp.IdentitySchema.Attributes) == 0 {
		t.Error("IdentitySchema() returned no attributes")
	}
	if _, ok := resp.IdentitySchema.Attributes["id"]; !ok {
		t.Error("IdentitySchema() missing 'id' attribute")
	}
}

func Test_powerSupervisorResource_UpgradeState(t *testing.T) {
	r := newPowerSupervisorKitResource()
	got := r.UpgradeState(context.Background())
	if got == nil {
		t.Fatal("UpgradeState() returned nil")
	}
	if _, ok := got[0]; !ok {
		t.Error("UpgradeState() missing version 0 upgrader")
	}
}

func Test_powerSupervisorDescriptor_toSDK(t *testing.T) {
	t.Run("maps all settings fields", func(t *testing.T) {
		model := powerSupervisorKitModel{
			DeviceMAC:         hwtypes.NewMACAddressValue("aa:bb:cc:dd:ee:ff"),
			Enabled:           types.BoolValue(true),
			HeartbeatInterval: util.DurationValue(60, time.Second),
			SilenceThreshold:  util.DurationValue(300, time.Second),
			PowerOffDuration:  util.DurationValue(120, time.Second),
		}
		got := powerSupervisorTestToSDK(t, &model)
		if util.OrZero(got.ClientMAC) != "aa:bb:cc:dd:ee:ff" {
			t.Errorf("ClientMAC = %q, want aa:bb:cc:dd:ee:ff", util.OrZero(got.ClientMAC))
		}
		if !util.OrZero(got.Enabled) {
			t.Error("Enabled should be true")
		}
		if util.OrZero(got.Settings.HeartbeatInterval) != 60 {
			t.Errorf("HeartbeatInterval = %d, want 60", util.OrZero(got.Settings.HeartbeatInterval))
		}
		if util.OrZero(got.Settings.SilenceThreshold) != 300 {
			t.Errorf("SilenceThreshold = %d, want 300", util.OrZero(got.Settings.SilenceThreshold))
		}
		if util.OrZero(got.Settings.PowerOffDuration) != 120 {
			t.Errorf("PowerOffDuration = %d, want 120", util.OrZero(got.Settings.PowerOffDuration))
		}
	})

	t.Run("disabled supervisor", func(t *testing.T) {
		model := powerSupervisorKitModel{
			DeviceMAC:         hwtypes.NewMACAddressValue("11:22:33:44:55:66"),
			Enabled:           types.BoolValue(false),
			HeartbeatInterval: util.DurationValue(30, time.Second),
			SilenceThreshold:  util.DurationValue(900, time.Second),
			PowerOffDuration:  util.DurationValue(60, time.Second),
		}
		got := powerSupervisorTestToSDK(t, &model)
		if util.OrZero(got.Enabled) {
			t.Error("Enabled should be false")
		}
		if util.OrZero(got.ClientMAC) != "11:22:33:44:55:66" {
			t.Errorf("ClientMAC = %q", util.OrZero(got.ClientMAC))
		}
	})
}

func Test_powerSupervisorDescriptor_toModel(t *testing.T) {
	t.Run("populates all fields", func(t *testing.T) {
		supervisor := &unifi.PowerSupervisor{
			ID:                  "sup-123",
			ClientMAC:           new("aa:bb:cc:dd:ee:ff"),
			Enabled:             new(true),
			ConsecutiveFailures: new(int(3)),
			Settings: unifi.PowerSupervisorSettings{
				HeartbeatInterval: new(int(60)),
				SilenceThreshold:  new(int(900)),
				PowerOffDuration:  new(int(120)),
			},
			PowerSources: []unifi.PowerSupervisorSource{
				{
					ClientPsuIndex:   new(int(0)),
					PowerSourceIndex: new(int(2)),
					PowerSourceMAC:   new("de:ad:be:ef:00:01"),
					PowerSourceType:  new("poe_port"),
				},
			},
		}
		model := powerSupervisorTestToModel(t, supervisor, "site1")
		if model.ID.ValueString() != "sup-123" {
			t.Errorf("ID = %q, want sup-123", model.ID.ValueString())
		}
		if model.Site.ValueString() != "site1" {
			t.Errorf("Site = %q, want site1", model.Site.ValueString())
		}
		if model.DeviceMAC.ValueString() != "aa:bb:cc:dd:ee:ff" {
			t.Errorf("DeviceMAC = %q", model.DeviceMAC.ValueString())
		}
		if !model.Enabled.ValueBool() {
			t.Error("Enabled should be true")
		}
		if model.ConsecutiveFailures.ValueInt64() != 3 {
			t.Errorf("ConsecutiveFailures = %d, want 3", model.ConsecutiveFailures.ValueInt64())
		}
		if model.PowerSources.IsNull() || model.PowerSources.IsUnknown() {
			t.Error("PowerSources should be a non-null list")
		}
		if len(model.PowerSources.Elements()) != 1 {
			t.Errorf("PowerSources len = %d, want 1", len(model.PowerSources.Elements()))
		}
	})

	t.Run("empty power sources", func(t *testing.T) {
		supervisor := &unifi.PowerSupervisor{
			ID:           "sup-456",
			ClientMAC:    new("11:22:33:44:55:66"),
			Enabled:      new(false),
			PowerSources: []unifi.PowerSupervisorSource{},
		}
		model := powerSupervisorTestToModel(t, supervisor, "default")
		if model.PowerSources.IsNull() {
			t.Error("PowerSources should be an empty list, not null")
		}
		if len(model.PowerSources.Elements()) != 0 {
			t.Errorf(
				"PowerSources should be empty, got %d elements",
				len(model.PowerSources.Elements()),
			)
		}
	})
}

func Test_powerSupervisorResource_ListResourceConfigSchema(t *testing.T) {
	r := newPowerSupervisorKitResource()
	resp := &fwlist.ListResourceSchemaResponse{}
	r.ListResourceConfigSchema(context.Background(), fwlist.ListResourceSchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("ListResourceConfigSchema() returned errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.Schema.Attributes["site"]; !ok {
		t.Error("ListResourceConfigSchema() missing 'site' attribute")
	}
}

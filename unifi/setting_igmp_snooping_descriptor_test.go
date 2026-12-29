package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestIgmpSnoopingSettingRoundTrip ports the "basic fields mapped" case of
// the deleted Test_settingResource_igmpSnoopingSettingToModel and the
// "enabled/network_ids overlaid onto base" cases of the deleted
// Test_settingResource_igmpSnoopingModelToSetting: model -> go-unifi
// setting -> model preserves enabled and network_ids. It now drives the
// Spec's own ToSDK/ToModel instead of the deleted
// igmpSnoopingModelToSetting/igmpSnoopingSettingToModel mappers -- which
// built a fresh settings.IgmpSnooping rather than overlaying onto a
// pre-read base, since a masked write no longer needs one (see this
// descriptor's own comment).
func TestIgmpSnoopingSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := igmpSnoopingKitSpec()

	networkIDs, diags := types.ListValueFrom(ctx, types.StringType, []string{"net-1", "net-2"})
	if diags.HasError() {
		t.Fatalf("building network_ids: %v", diags)
	}
	in := &settingIgmpSnoopingModel{
		Enabled:    types.BoolValue(true),
		NetworkIDs: networkIDs,
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if !util.OrZero(sdk.Enabled) || len(sdk.NetworkIDs) != 2 || sdk.NetworkIDs[0] != "net-1" {
		t.Fatalf("ToSDK = %+v, want enabled network_ids=[net-1 net-2]", sdk)
	}

	var out settingIgmpSnoopingModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if !out.Enabled.ValueBool() {
		t.Error("Enabled should be true")
	}
	var ids []string
	if diags := out.NetworkIDs.ElementsAs(ctx, &ids, false); diags.HasError() {
		t.Fatalf("reading network_ids: %v", diags)
	}
	if len(ids) != 2 || ids[0] != "net-1" {
		t.Errorf("network_ids = %v, want [net-1 net-2]", ids)
	}
}

// TestIgmpSnoopingSpecReadsEmptyNetworkIDs ports the "empty network ids"
// case of the deleted Test_settingResource_igmpSnoopingSettingToModel: a
// controller read with no network_ids still decodes enabled correctly and
// produces no diagnostics. It now drives the Spec's own ToModel.
func TestIgmpSnoopingSpecReadsEmptyNetworkIDs(t *testing.T) {
	ctx := context.Background()
	spec := igmpSnoopingKitSpec()

	sdk := &settings.IgmpSnooping{Enabled: new(false), NetworkIDs: nil}
	var out settingIgmpSnoopingModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.Enabled.ValueBool() {
		t.Error("Enabled should be false")
	}
}

// A plan that configures only "enabled" writes only "enabled".
func TestIgmpSnoopingSpecPatchesOnlyEnabled(t *testing.T) {
	body, diags := igmpSnoopingKitSpec().PatchBody(t.Context(), &settingIgmpSnoopingModel{
		Enabled:    types.BoolValue(true),
		NetworkIDs: types.ListNull(types.StringType),
	}, &settingIgmpSnoopingModel{})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if len(body) != 1 || body["enabled"] != true {
		t.Errorf("patch = %v, want enabled alone", body)
	}
}

// TestIgmpSnoopingNestedSchemaHasExactlyItsAttributes guards
// igmpSnoopingNestedSchema's type assertion against a generator regression:
// "igmp_snooping" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this pins
// the shape ahead of that.
func TestIgmpSnoopingNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	attr, ok := built.Attributes["igmp_snooping"]
	if !ok {
		t.Fatal(`the generated setting schema has no "igmp_snooping" attribute`)
	}
	if attr.IsComputed() {
		t.Error(`"igmp_snooping" is Computed; it is expected to stay Optional-only`)
	}
	nested := igmpSnoopingNestedSchema(ctx)
	if len(nested.Attributes) != 15 {
		t.Errorf("igmp_snooping has %d attribute(s), want 15; update igmpSnoopingKitSpec and this count together",
			len(nested.Attributes))
	}
}

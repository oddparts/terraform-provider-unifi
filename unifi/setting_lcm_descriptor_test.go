package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// TestLcmSettingRoundTrip exercises the whole lcm struct through the Spec's
// own ToSDK/ToModel: model -> go-unifi setting -> model preserves the
// fields.
func TestLcmSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := lcmKitSpec()

	in := &settingLcmModel{
		Brightness:  types.Int64Value(50),
		Enabled:     types.BoolValue(true),
		IdleTimeout: types.Int64Value(300),
		Sync:        types.BoolValue(true),
		TouchEvent:  types.BoolValue(false),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if sdk.Brightness == nil || *sdk.Brightness != 50 || !util.OrZero(sdk.Enabled) ||
		sdk.IDleTimeout == nil || *sdk.IDleTimeout != 300 || !util.OrZero(sdk.Sync) || util.OrZero(sdk.TouchEvent) {
		t.Fatalf("ToSDK = %+v, want brightness=50 enabled idle=300 sync !touch_event", sdk)
	}

	var out settingLcmModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.Brightness.ValueInt64() != 50 || !out.Enabled.ValueBool() ||
		out.IdleTimeout.ValueInt64() != 300 || !out.Sync.ValueBool() || out.TouchEvent.ValueBool() {
		t.Errorf("lcm round-trip mismatch: %+v", out)
	}
}

// TestLcmSpecOmitsAnUnsetBrightness ports the deleted TestLcmOmitsUnsetInts:
// the #288 guard, now Int64PtrField{OmitZero: true}. A null or unknown
// brightness/idle_timeout must never reach the wire as a pointer to zero --
// the controller rejects 0 as out of range for both (1-100, 10-3600). It
// now drives the Spec's own ToSDK instead of the deleted lcmModelToSetting.
func TestLcmSpecOmitsAnUnsetBrightness(t *testing.T) {
	ctx := context.Background()
	spec := lcmKitSpec()

	in := &settingLcmModel{
		Enabled:     types.BoolValue(true),
		Brightness:  types.Int64Null(),
		IdleTimeout: types.Int64Unknown(),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if sdk.Brightness != nil || sdk.IDleTimeout != nil {
		t.Errorf("unset lcm ints must be omitted: brightness=%v idle=%v",
			sdk.Brightness, sdk.IDleTimeout)
	}
}

// TestLcmNestedSchemaHasExactlyItsAttributes guards lcmNestedSchema's type
// assertion against a generator regression: "lcm" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestLcmNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["lcm"]; !ok {
		t.Fatal(`the generated setting schema has no "lcm" attribute`)
	}
	nested := lcmNestedSchema(ctx)
	if len(nested.Attributes) != 5 {
		t.Errorf("lcm has %d attribute(s), want 5; update lcmKitSpec and this count together",
			len(nested.Attributes))
	}
}

package unifi

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestRadiusAfterReceiveKeepsThePlansSecretWhenNamed pins radiusAfterReceive
// against the deleted radiusSettingToModel's own behaviour, read off
// setting_resource.go before the migration (git history) and reproduced
// here exactly: an unconfigured secret (prior null or unknown) always comes
// back null, and a configured one surfaces whatever Spec.ToModel already
// decoded off the wire -- the controller's own echo -- not the prior/plan
// string verbatim. The two subtests below are the deleted
// Test_settingResource_radiusSettingToModel's own two cases, ported.
func TestRadiusAfterReceiveKeepsThePlansSecretWhenNamed(t *testing.T) {
	ctx := context.Background()
	spec := radiusKitSpec()

	t.Run("nil secret plan produces null secret model", func(t *testing.T) {
		sdk := &settings.Radius{
			AccountingEnabled: new(true),
			Secret:            new("remote-secret"),
		}
		var model settingRadiusModel
		if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
			t.Fatalf("ToModel: %v", diags)
		}
		prior := settingRadiusModel{Secret: types.StringNull()}
		if diags := radiusAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
			t.Fatalf("radiusAfterReceive: %v", diags)
		}
		if !model.Secret.IsNull() {
			t.Errorf("secret = %q, want null when the plan never named it (regardless of the "+
				"controller's live value)", model.Secret.ValueString())
		}
	})

	t.Run("non-null secret plan reflects remote value", func(t *testing.T) {
		sdk := &settings.Radius{Secret: new("the-secret")}
		var model settingRadiusModel
		if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
			t.Fatalf("ToModel: %v", diags)
		}
		// prior names secret with a DIFFERENT string than the wire holds --
		// the point of this case is that radiusAfterReceive does not
		// restore "old"; it leaves the controller's own decoded echo alone.
		prior := settingRadiusModel{Secret: types.StringValue("old")}
		if diags := radiusAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
			t.Fatalf("radiusAfterReceive: %v", diags)
		}
		if model.Secret.ValueString() != "the-secret" {
			t.Errorf("secret = %q, want %q (the controller's own echo, not the prior string)",
				model.Secret.ValueString(), "the-secret")
		}
	})
}

// TestRadiusSettingRoundTrip ports the deleted TestSettingBlocksRoundTrip-
// style coverage of radiusModelToSetting/radiusSettingToModel's "non-null
// fields overlay" case (Test_settingResource_radiusModelToSetting,
// setting_resource_test.go): model -> go-unifi setting -> model preserves
// every field, including interim_update_interval's GoDuration<->seconds
// conversion. It now drives the Spec's own ToSDK/ToModel instead of the
// deleted mappers. The base-unchanged-on-null-plan half of the old test is
// not ported: that is Int64PtrField/BoolField/StringField/DurationPtrField's
// own generic null-leaves-SDK-untouched behaviour (internal/resourcekit's
// own field tests), not anything radius-specific.
func TestRadiusSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := radiusKitSpec()

	in := &settingRadiusModel{
		AccountingEnabled:     types.BoolValue(true),
		Enabled:               types.BoolValue(true),
		AcctPort:              types.Int64Value(1813),
		AuthPort:              types.Int64Value(1812),
		InterimUpdateInterval: timetypes.NewGoDurationValue(time.Hour),
		Secret:                types.StringValue("mysecret"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if !util.OrZero(sdk.AccountingEnabled) || !util.OrZero(sdk.Enabled) {
		t.Errorf("ToSDK: AccountingEnabled/Enabled = %v/%v, want true/true",
			util.OrZero(sdk.AccountingEnabled), util.OrZero(sdk.Enabled))
	}
	if sdk.AcctPort == nil || *sdk.AcctPort != 1813 {
		t.Errorf("ToSDK: AcctPort = %v, want 1813", sdk.AcctPort)
	}
	if sdk.AuthPort == nil || *sdk.AuthPort != 1812 {
		t.Errorf("ToSDK: AuthPort = %v, want 1812", sdk.AuthPort)
	}
	if sdk.InterimUpdateInterval == nil || *sdk.InterimUpdateInterval != 3600 {
		t.Errorf("ToSDK: InterimUpdateInterval = %v, want 3600", sdk.InterimUpdateInterval)
	}
	if util.OrZero(sdk.Secret) != "mysecret" {
		t.Errorf("ToSDK: Secret = %q, want mysecret", util.OrZero(sdk.Secret))
	}

	var out settingRadiusModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if !out.AccountingEnabled.ValueBool() || !out.Enabled.ValueBool() {
		t.Errorf("ToModel: AccountingEnabled/Enabled = %v/%v, want true/true",
			out.AccountingEnabled, out.Enabled)
	}
	if out.AcctPort.ValueInt64() != 1813 {
		t.Errorf("ToModel: AcctPort = %v, want 1813", out.AcctPort)
	}
	if out.AuthPort.ValueInt64() != 1812 {
		t.Errorf("ToModel: AuthPort = %v, want 1812", out.AuthPort)
	}
	gotDuration, diags := out.InterimUpdateInterval.ValueGoDuration()
	if diags.HasError() || gotDuration != time.Hour {
		t.Errorf("ToModel: InterimUpdateInterval = %v, want 1h0m0s", gotDuration)
	}
	if out.Secret.ValueString() != "mysecret" {
		t.Errorf("ToModel: Secret = %q, want mysecret", out.Secret.ValueString())
	}
}

// TestRadiusNestedSchemaHasExactlyItsAttributes guards radiusNestedSchema's
// type assertion against a generator regression: "radius" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestRadiusNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["radius"]; !ok {
		t.Fatal(`the generated setting schema has no "radius" attribute`)
	}
	nested := radiusNestedSchema(ctx)
	if len(nested.Attributes) != 6 {
		t.Errorf("radius has %d attribute(s), want 6; update radiusKitSpec and this count together",
			len(nested.Attributes))
	}
}

// TestRadiusOmitsAZeroTheControllerRejects is setting_radius's own local
// version of the OmitZeroProblems census, the same shape as
// TestNetflowOmitsAZeroTheControllerRejects: unifi_setting is not walked by
// the global census (settingResource does not implement OmitZeroProblems),
// so this section gates its own Int64PtrFields against
// settings.FieldConstraints["SettingRadius"] by hand.
func TestRadiusOmitsAZeroTheControllerRejects(t *testing.T) {
	constraints := make(map[string]ui.FieldConstraint, len(settings.FieldConstraints["SettingRadius"]))
	for wire, constraint := range settings.FieldConstraints["SettingRadius"] {
		constraints[wire] = ui.FieldConstraint(constraint)
	}
	for _, problem := range resourcekit.OmitZeroProblems(radiusKitSpec(), constraints, nil) {
		t.Error(problem)
	}
}

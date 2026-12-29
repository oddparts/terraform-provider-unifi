package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestSnmpAfterReceiveKeepsThePlansSecretWhenNamed pins snmpAfterReceive
// against the shape Task 0's live-controller probe measured: the controller
// echoes community and x_password back verbatim (no mask, no hash), so
// snmpAfterReceive's only job is the same plan-conditioned null
// radiusAfterReceive applies to radius.secret -- an unconfigured secret
// (prior null or unknown) always comes back null, and a configured one
// surfaces whatever Spec.ToModel already decoded off the wire, not the
// prior/plan string verbatim. Both secrets get their own subtest pair; the
// two are independent (each nulled on its own prior), so a case that names
// one and not the other is included too.
func TestSnmpAfterReceiveKeepsThePlansSecretWhenNamed(t *testing.T) {
	ctx := context.Background()
	spec := snmpKitSpec()

	t.Run("nil community and password plan produces null community and password model", func(t *testing.T) {
		sdk := &settings.Snmp{
			Community: new("remote-community"),
			Password:  new("remote-password"),
			Username:  new("remote-user"),
		}
		var model settingSnmpModel
		if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
			t.Fatalf("ToModel: %v", diags)
		}
		prior := settingSnmpModel{Community: types.StringNull(), Password: types.StringNull()}
		if diags := snmpAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
			t.Fatalf("snmpAfterReceive: %v", diags)
		}
		if !model.Community.IsNull() {
			t.Errorf("community = %q, want null when the plan never named it", model.Community.ValueString())
		}
		if !model.Password.IsNull() {
			t.Errorf("password = %q, want null when the plan never named it", model.Password.ValueString())
		}
		// username carries no AfterReceive treatment: it is not a secret, so
		// the ordinary unconditional-mirror read stands even though the
		// plan named neither secret.
		if model.Username.ValueString() != "remote-user" {
			t.Errorf("username = %q, want %q (username is not plan-conditioned)",
				model.Username.ValueString(), "remote-user")
		}
	})

	t.Run("non-null community and password plan reflects the controller's own echo", func(t *testing.T) {
		sdk := &settings.Snmp{Community: new("the-community"), Password: new("the-password")}
		var model settingSnmpModel
		if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
			t.Fatalf("ToModel: %v", diags)
		}
		// prior names both secrets with DIFFERENT strings than the wire
		// holds -- the point of this case is that snmpAfterReceive does not
		// restore "old"; it leaves the controller's own decoded echo alone,
		// the same distinction radiusAfterReceive's own comment makes.
		prior := settingSnmpModel{
			Community: types.StringValue("old-community"),
			Password:  types.StringValue("old-password"),
		}
		if diags := snmpAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
			t.Fatalf("snmpAfterReceive: %v", diags)
		}
		if model.Community.ValueString() != "the-community" {
			t.Errorf("community = %q, want %q (the controller's own echo, not the prior string)",
				model.Community.ValueString(), "the-community")
		}
		if model.Password.ValueString() != "the-password" {
			t.Errorf("password = %q, want %q (the controller's own echo, not the prior string)",
				model.Password.ValueString(), "the-password")
		}
	})

	t.Run("only community named nulls password alone", func(t *testing.T) {
		sdk := &settings.Snmp{Community: new("the-community"), Password: new("the-password")}
		var model settingSnmpModel
		if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
			t.Fatalf("ToModel: %v", diags)
		}
		prior := settingSnmpModel{
			Community: types.StringValue("the-community"),
			Password:  types.StringNull(),
		}
		if diags := snmpAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
			t.Fatalf("snmpAfterReceive: %v", diags)
		}
		if model.Community.ValueString() != "the-community" {
			t.Errorf("community = %q, want %q", model.Community.ValueString(), "the-community")
		}
		if !model.Password.IsNull() {
			t.Errorf("password = %q, want null (the plan never named it, independent of community)",
				model.Password.ValueString())
		}
	})
}

// TestSnmpSettingRoundTrip drives snmpKitSpec's own ToSDK/ToModel over every
// field, the same shape TestRadiusSettingRoundTrip pins for radius.
func TestSnmpSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := snmpKitSpec()

	in := &settingSnmpModel{
		Community: types.StringValue("my-community"),
		Enabled:   types.BoolValue(true),
		EnabledV3: types.BoolValue(true),
		Password:  types.StringValue("my-password"),
		Username:  types.StringValue("my-user"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if util.OrZero(sdk.Community) != "my-community" {
		t.Errorf("ToSDK: Community = %q, want my-community", util.OrZero(sdk.Community))
	}
	if !util.OrZero(sdk.Enabled) || !util.OrZero(sdk.EnabledV3) {
		t.Errorf("ToSDK: Enabled/EnabledV3 = %v/%v, want true/true", util.OrZero(sdk.Enabled), util.OrZero(sdk.EnabledV3))
	}
	if util.OrZero(sdk.Password) != "my-password" {
		t.Errorf("ToSDK: Password = %q, want my-password", util.OrZero(sdk.Password))
	}
	if util.OrZero(sdk.Username) != "my-user" {
		t.Errorf("ToSDK: Username = %q, want my-user", util.OrZero(sdk.Username))
	}

	var out settingSnmpModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.Community.ValueString() != "my-community" {
		t.Errorf("ToModel: Community = %q, want my-community", out.Community.ValueString())
	}
	if !out.Enabled.ValueBool() || !out.EnabledV3.ValueBool() {
		t.Errorf("ToModel: Enabled/EnabledV3 = %v/%v, want true/true", out.Enabled, out.EnabledV3)
	}
	if out.Password.ValueString() != "my-password" {
		t.Errorf("ToModel: Password = %q, want my-password", out.Password.ValueString())
	}
	if out.Username.ValueString() != "my-user" {
		t.Errorf("ToModel: Username = %q, want my-user", out.Username.ValueString())
	}
}

// TestSnmpNestedSchemaHasExactlyItsAttributes guards snmpNestedSchema's type
// assertion against a generator regression: "snmp" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestSnmpNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["snmp"]; !ok {
		t.Fatal(`the generated setting schema has no "snmp" attribute`)
	}
	nested := snmpNestedSchema(ctx)
	if len(nested.Attributes) != 5 {
		t.Errorf("snmp has %d attribute(s), want 5; update snmpKitSpec and this count together",
			len(nested.Attributes))
	}
}

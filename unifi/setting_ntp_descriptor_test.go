package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestNtpSettingRoundTrip ports TestSettingBlocksRoundTrip's ntp subtest
// (setting_resource_test.go), which exercised
// ntpModelToSetting/ntpSettingToModel directly: model -> go-unifi setting ->
// model preserves the fields. It now drives the Spec's own ToSDK/ToModel
// instead of the deleted mappers.
func TestNtpSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := ntpKitSpec()

	in := &settingNtpModel{
		NTPServer1:        types.StringValue("pool.ntp.org"),
		SettingPreference: types.StringValue("manual"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	var out settingNtpModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.NTPServer1.ValueString() != "pool.ntp.org" || out.SettingPreference.ValueString() != "manual" {
		t.Errorf("ntp round-trip mismatch: %+v", out)
	}
}

// TestNtpSettingRoundTripStateNormalization ports the deleted
// TestNtpSettingStateNormalization: the controller's "" for an unset NTP
// server -- a valid configured value -- isn't rewritten to null during the
// post-apply read. It now drives the Spec's own ToSDK/ToModel.
func TestNtpSettingRoundTripStateNormalization(t *testing.T) {
	ctx := context.Background()
	spec := ntpKitSpec()

	in := &settingNtpModel{
		NTPServer1:        types.StringValue("pool.ntp.org"),
		NTPServer2:        types.StringValue(""),
		NTPServer3:        types.StringNull(),
		NTPServer4:        types.StringNull(),
		SettingPreference: types.StringValue("manual"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	var state settingNtpModel
	if diags := spec.ToModel(ctx, sdk, &state, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if state.NTPServer1.ValueString() != "pool.ntp.org" {
		t.Errorf("ntp_server_1 = %q, want pool.ntp.org", state.NTPServer1.ValueString())
	}
	for key, value := range map[string]types.String{
		"ntp_server_2": state.NTPServer2,
		"ntp_server_3": state.NTPServer3,
		"ntp_server_4": state.NTPServer4,
	} {
		if value.IsNull() || value.IsUnknown() || value.ValueString() != "" {
			t.Errorf("%s = %v, want known empty string", key, value)
		}
	}
}

// TestNtpNestedSchemaHasExactlyItsAttributes guards ntpNestedSchema's type
// assertion against a generator regression: "ntp" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestNtpNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ntp"]; !ok {
		t.Fatal(`the generated setting schema has no "ntp" attribute`)
	}
	nested := ntpNestedSchema(ctx)
	if len(nested.Attributes) != 5 {
		t.Errorf("ntp has %d attribute(s), want 5; update ntpKitSpec and this count together",
			len(nested.Attributes))
	}
}

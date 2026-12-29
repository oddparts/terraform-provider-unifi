package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// TestSyslogSettingRoundTrip ports the deleted TestSettingBlocksRoundTrip's
// syslog subtest (setting_resource_test.go), which exercised
// syslogModelToSetting/syslogSettingToModel directly: model -> go-unifi
// setting -> model preserves the fields. It now drives the Spec's own
// ToSDK/ToModel instead of the deleted mappers.
func TestSyslogSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := syslogKitSpec()

	contents, diags := types.ListValueFrom(ctx, types.StringType, []string{"device", "client"})
	if diags.HasError() {
		t.Fatalf("building contents: %v", diags)
	}
	in := &settingSyslogModel{
		Enabled:  types.BoolValue(true),
		IP:       types.StringValue("10.0.0.9"),
		Port:     types.Int64Value(514),
		Contents: contents,
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if !util.OrZero(sdk.Enabled) || util.OrZero(sdk.IP) != "10.0.0.9" || sdk.Port == nil ||
		*sdk.Port != 514 || len(sdk.Contents) != 2 {
		t.Fatalf("ToSDK = %+v, want enabled ip=10.0.0.9 port=514 contents len 2", sdk)
	}

	var out settingSyslogModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	var gotContents []string
	if diags := out.Contents.ElementsAs(ctx, &gotContents, false); diags.HasError() {
		t.Fatalf("reading contents: %v", diags)
	}
	if out.IP.ValueString() != "10.0.0.9" || len(gotContents) != 2 {
		t.Errorf("syslog round-trip mismatch: %+v", out)
	}
}

// TestSyslogSpecOmitsAnUnsetPort ports the deleted TestSyslogOmitsUnsetPorts:
// the #303 guard, now Int64PtrField{OmitZero: true}. An unset port /
// netconsole_port must never reach the wire as a pointer to zero -- the
// controller rejects port 0. It now drives the Spec's own ToSDK instead of
// the deleted syslogModelToSetting.
func TestSyslogSpecOmitsAnUnsetPort(t *testing.T) {
	ctx := context.Background()
	spec := syslogKitSpec()

	m := &settingSyslogModel{
		Enabled:        types.BoolValue(true),
		IP:             types.StringValue("10.0.10.15"),
		Port:           types.Int64Value(1514),
		NetconsolePort: types.Int64Null(), // netconsole disabled / unset
		Contents:       types.ListNull(types.StringType),
	}
	sdk, diags := spec.ToSDK(ctx, m)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if sdk.NetconsolePort != nil {
		t.Errorf("netconsole_port must be omitted when unset, got %d", *sdk.NetconsolePort)
	}
	if sdk.Port == nil || *sdk.Port != 1514 {
		t.Errorf("port = %v, want 1514", sdk.Port)
	}

	// Unknown (Optional+Computed at create) must also omit, not send 0.
	m.Port = types.Int64Unknown()
	sdk, diags = spec.ToSDK(ctx, m)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}
	if sdk.Port != nil {
		t.Errorf("unknown port must be omitted, got %d", *sdk.Port)
	}
}

// TestSyslogNestedSchemaHasExactlyItsAttributes guards syslogNestedSchema's
// type assertion against a generator regression: "syslog" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestSyslogNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["syslog"]; !ok {
		t.Fatal(`the generated setting schema has no "syslog" attribute`)
	}
	nested := syslogNestedSchema(ctx)
	if len(nested.Attributes) != 11 {
		t.Errorf("syslog has %d attribute(s), want 11; update syslogKitSpec and this count together",
			len(nested.Attributes))
	}
}

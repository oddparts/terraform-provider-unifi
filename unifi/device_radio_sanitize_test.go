package unifi

import (
	"strings"
	"testing"

	"oddparts.dev/go-unifi/unifi"
)

// Adopted from the hand-written resource's udm_update_fix_test.go, adapted
// to sanitizeRadioForUpdate's home in device_patch.go and to the
// fork's pinned go-unifi SDK.
//
// Not ported: every assisted_roaming_* case. The upstream fix also
// sanitized DeviceRadioTable.AssistedRoamingEnabled/AssistedRoamingRssi,
// but this fork's go-unifi has no such fields (see dropAssistedRoaming) --
// UniFi Network 10.x dropped assisted roaming from the radio_table API
// surface this SDK targets.
//
// Not ported: TestBuildMinimalUpdateDevice_UsesProvidedPortOverrides. The
// hand-written buildMinimalUpdateDevice doesn't exist in the kit -- device
// writes go through a masked UpdateDeviceFields instead of a whole-object
// PUT -- and its intent (an update with no declared port_override blocks
// must never touch port_overrides at all) is held by
// Test_deviceUpdate_noDeclaredPorts_sendsNoPortArray in device_resource_test.go.

func TestSanitizeRadioForUpdate(t *testing.T) {
	cases := []struct {
		name string
		in   unifi.DeviceRadioTablePatch
		want func(unifi.DeviceRadioTablePatch) bool
	}{
		{
			"min_rssi 0 dropped when disabled",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(false), MinRssi: unifi.Set[int64](0)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.MinRssi.IsZero() },
		},
		{
			"min_rssi kept when enabled+valid",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-82)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.MinRssi == unifi.Set[int64](-82) },
		},
		{
			"min_rssi >=0 dropped even if enabled",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](0)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.MinRssi.IsZero() },
		},
		{
			"min_rssi out-of-range high (-10) dropped",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-10)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.MinRssi.IsZero() },
		},
		{
			"min_rssi out-of-range low (-95) dropped",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-95)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.MinRssi.IsZero() },
		},
		{
			"min_rssi boundary -90 kept",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-90)},
			func(r unifi.DeviceRadioTablePatch) bool { return !r.MinRssi.IsZero() },
		},
		{
			"maxsta 0 dropped",
			unifi.DeviceRadioTablePatch{Maxsta: unifi.Set[int64](0)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.Maxsta.IsZero() },
		},
		{
			"maxsta 201 out-of-range dropped",
			unifi.DeviceRadioTablePatch{Maxsta: unifi.Set[int64](201)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.Maxsta.IsZero() },
		},
		{
			"maxsta 200 boundary kept",
			unifi.DeviceRadioTablePatch{Maxsta: unifi.Set[int64](200)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.Maxsta == unifi.Set[int64](200) },
		},
		{
			"sens_level 0 dropped when disabled",
			unifi.DeviceRadioTablePatch{SensLevelEnabled: unifi.Set(false), SensLevel: unifi.Set[int64](0)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.SensLevel.IsZero() },
		},
		{
			"sens_level out-of-range (-10) dropped even if enabled",
			unifi.DeviceRadioTablePatch{SensLevelEnabled: unifi.Set(true), SensLevel: unifi.Set[int64](-10)},
			func(r unifi.DeviceRadioTablePatch) bool { return r.SensLevel.IsZero() },
		},
		{
			"sens_level in-range (-70) kept when enabled",
			unifi.DeviceRadioTablePatch{SensLevelEnabled: unifi.Set(true), SensLevel: unifi.Set[int64](-70)},
			func(r unifi.DeviceRadioTablePatch) bool { return !r.SensLevel.IsZero() },
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.in
			_ = sanitizeRadioForUpdate(
				"ng",
				&r,
			) // diagnostic-emission behavior is covered by TestSanitizeRadioForUpdate_WarnsWhenEnabledAndOutOfRange
			if !c.want(r) {
				t.Fatalf("sanitize failed: %+v", r)
			}
		})
	}
}

// TestSanitizeRadioForUpdate_WarnsWhenEnabledAndOutOfRange: an out-of-range
// value is dropped either way (the controller would reject it), but if the
// field was enabled -- the user actually declared and turned on that
// setting -- the drop must be visible as a warning, not a silent no-op.
// Disabled (or simply unset) fields drop silently, same as before.
func TestSanitizeRadioForUpdate_WarnsWhenEnabledAndOutOfRange(t *testing.T) {
	cases := []struct {
		name      string
		in        unifi.DeviceRadioTablePatch
		wantWarn  bool
		wantField string
	}{
		{
			"min_rssi enabled+out-of-range warns",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-10)},
			true,
			"min_rssi",
		},
		{
			"min_rssi disabled+out-of-range silent",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(false), MinRssi: unifi.Set[int64](-10)},
			false,
			"",
		},
		{
			"min_rssi enabled+in-range silent",
			unifi.DeviceRadioTablePatch{MinRssiEnabled: unifi.Set(true), MinRssi: unifi.Set[int64](-80)},
			false,
			"",
		},
		{
			"maxsta out-of-range (non-zero) warns",
			unifi.DeviceRadioTablePatch{Maxsta: unifi.Set[int64](201)},
			true,
			"maxsta",
		},
		{"maxsta in-range silent", unifi.DeviceRadioTablePatch{Maxsta: unifi.Set[int64](50)}, false, ""},
		{
			"sens_level enabled+out-of-range warns",
			unifi.DeviceRadioTablePatch{SensLevelEnabled: unifi.Set(true), SensLevel: unifi.Set[int64](-10)},
			true,
			"sens_level",
		},
		{
			"sens_level disabled+out-of-range silent",
			unifi.DeviceRadioTablePatch{SensLevelEnabled: unifi.Set(false), SensLevel: unifi.Set[int64](-10)},
			false,
			"",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.in
			diags := sanitizeRadioForUpdate("ng", &r)
			if c.wantWarn && len(diags) == 0 {
				t.Fatalf("expected a warning diagnostic, got none")
			}
			if !c.wantWarn && len(diags) != 0 {
				t.Fatalf("expected no diagnostics, got: %+v", diags)
			}
			if c.wantWarn {
				found := false
				for _, d := range diags {
					if strings.Contains(d.Detail(), c.wantField) &&
						strings.Contains(d.Detail(), "ng") {
						found = true
					}
				}
				if !found {
					t.Fatalf(
						"expected a warning mentioning field %q and radio %q, got: %+v",
						c.wantField,
						"ng",
						diags,
					)
				}
			}
		})
	}
}

package unifi

import "testing"

func TestSettingDpiWire(t *testing.T) {
	col := settingCollection(settingDoc("dpi", map[string]any{"fingerprintingEnabled": true}))
	requireSettingWire(t, "dpi", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{"enabled": true, "fingerprinting_enabled": true}},
		{"every zero value", map[string]any{"enabled": false, "fingerprinting_enabled": false}},
	})
}

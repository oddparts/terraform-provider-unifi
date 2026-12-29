package unifi

import "testing"

func TestSettingGlobalNetworkWire(t *testing.T) {
	// The section's only member is computed, so nothing can be configured.
	col := settingCollection(settingDoc("global_network", map[string]any{"default_security_posture": "ALLOW"}))
	requireSettingWire(t, "global_network", col, []wireStep{
		{"adopt the section", map[string]any{}},
	})
}

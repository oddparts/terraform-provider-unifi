package unifi

import "testing"

func TestSettingNetworkOptimizationWire(t *testing.T) {
	col := settingCollection(settingDoc("network_optimization", map[string]any{"enabled": false}))
	requireSettingWire(t, "network_optimization", col, []wireStep{
		{"adopt the section", map[string]any{"enabled": true}},
		{"every zero value", map[string]any{"enabled": false}},
		{"change it back", map[string]any{"enabled": true}},
	})
}

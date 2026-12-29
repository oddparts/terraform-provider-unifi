package unifi

import "testing"

func TestSettingTeleportWire(t *testing.T) {
	col := settingCollection(settingDoc("teleport", map[string]any{"subnet_cidr": "10.20.0.0/24"}))
	requireSettingWire(t, "teleport", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{"enabled": true, "subnet_cidr": "10.30.0.0/24"}},
		{"every zero value", map[string]any{"enabled": false, "subnet_cidr": ""}},
	})
}

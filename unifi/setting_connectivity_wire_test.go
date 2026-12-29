package unifi

import "testing"

func TestSettingConnectivityWire(t *testing.T) {
	col := settingCollection(settingDoc("connectivity", map[string]any{"uplink_host": "stored.example"}))
	all := map[string]any{
		"enable_isolated_wlan": true, "enabled": true, "mlo_mesh_enabled": true,
		"uplink_host": "10.0.0.1", "uplink_type": "gateway",
	}
	requireSettingWire(t, "connectivity", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", all},
		{"every zero value", map[string]any{
			"enable_isolated_wlan": false, "enabled": false, "mlo_mesh_enabled": false,
			"uplink_host": "", "uplink_type": "",
		}},
	})
}

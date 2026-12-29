package unifi

import "testing"

func TestSettingNetflowWire(t *testing.T) {
	col := settingCollection(settingDoc("netflow", map[string]any{"port": 2055}))
	requireSettingWire(t, "netflow", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{
			"auto_engine_id_enabled": true, "enabled": true, "engine_id": 7, "export_frequency": 30,
			"network_ids": []any{"net-lan", "net-iot"}, "port": 9995, "refresh_rate": 20,
			"sampling_mode": "random", "sampling_rate": 100, "server": "10.0.0.5", "version": 10,
		}},
		// port, sampling_mode, sampling_rate, server and version reject a zero;
		// engine_id is in TestSettingZeroValueIsKept.
		{"every zero value and empty list", map[string]any{
			"auto_engine_id_enabled": false, "enabled": false, "export_frequency": 0,
			"network_ids": []any{}, "refresh_rate": 0,
		}},
	})
}

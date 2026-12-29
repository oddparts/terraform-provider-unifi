package unifi

import "testing"

func TestSettingDeviceSupervisionWire(t *testing.T) {
	col := settingCollection(settingDoc("device_supervision", map[string]any{"silence_threshold_seconds": 600}))
	requireSettingWire(t, "device_supervision", col, []wireStep{
		{"adopt the section with one member", map[string]any{"global_supervision_enabled": true}},
		{"change it", map[string]any{"global_supervision_enabled": false}},
		{"set every member", map[string]any{
			"global_supervision_enabled": true, "heartbeat_interval_seconds": 120,
			"power_off_duration_seconds": 90, "silence_threshold_seconds": 900,
		}},
		// The integers reject zero.
		{"every zero value", map[string]any{"global_supervision_enabled": false}},
	})
}

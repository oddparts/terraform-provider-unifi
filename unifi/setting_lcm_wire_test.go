package unifi

import "testing"

func TestSettingLcmWire(t *testing.T) {
	col := settingCollection(settingDoc("lcm", map[string]any{"brightness": 80}))
	requireSettingWire(t, "lcm", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{
			"brightness": 50, "enabled": true, "idle_timeout": 300, "sync": true, "touch_event": true,
		}},
		// The integers reject zero.
		{"every zero value", map[string]any{"enabled": false, "sync": false, "touch_event": false}},
	})
}

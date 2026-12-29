package unifi

import "testing"

func TestSettingAutoSpeedtestWire(t *testing.T) {
	col := settingCollection(settingDoc("auto_speedtest", map[string]any{"cron_expr": "0 3 * * *", "enabled": false}))
	requireSettingWire(t, "auto_speedtest", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{"enabled": true, "cron_expr": "30 4 * * 1"}},
		{"every zero value", map[string]any{"enabled": false, "cron_expr": ""}},
	})
}

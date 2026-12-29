package unifi

import "testing"

func TestSettingDashboardWire(t *testing.T) {
	col := settingCollection(settingDoc("dashboard", map[string]any{"layout_preference": "auto"}))
	widget := func(name string, enabled bool) map[string]any {
		return map[string]any{"name": name, "enabled": enabled}
	}
	requireSettingWire(t, "dashboard", col, []wireStep{
		{"adopt the section with one member", map[string]any{"layout_preference": "manual"}},
		{"change it", map[string]any{"layout_preference": "auto"}},
		{"set every member", map[string]any{
			"layout_preference": "manual", "widgets": []any{widget("wifi_channels", true)},
		}},
		{"add a widget", map[string]any{
			"layout_preference": "manual",
			"widgets":           []any{widget("wifi_channels", true), widget("wan_activity", true)},
		}},
		{"change a widget", map[string]any{
			"layout_preference": "manual",
			"widgets":           []any{widget("wifi_channels", false), widget("wan_activity", true)},
		}},
		{"remove a widget", map[string]any{
			"layout_preference": "manual", "widgets": []any{widget("wan_activity", true)},
		}},
		{"empty the list", map[string]any{"layout_preference": "manual", "widgets": []any{}}},
		{"name widgets and no layout", map[string]any{"widgets": []any{widget("wan_activity", true)}}},
	})
}

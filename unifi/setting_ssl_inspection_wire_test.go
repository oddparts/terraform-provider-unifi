package unifi

import "testing"

func TestSettingSslInspectionWire(t *testing.T) {
	col := settingCollection(settingDoc("ssl_inspection", map[string]any{"state": "off"}))
	requireSettingWire(t, "ssl_inspection", col, []wireStep{
		{"adopt the section", map[string]any{"state": "simple"}},
		{"change it", map[string]any{"state": "advanced"}},
		{"turn it off", map[string]any{"state": "off"}},
	})
}

package unifi

import "testing"

func TestSettingGlobalNatWire(t *testing.T) {
	col := settingCollection(settingDoc("global_nat", map[string]any{"excluded_network_ids": []any{"net-stored"}}))
	requireSettingWire(t, "global_nat", col, []wireStep{
		{"adopt the section with one member", map[string]any{"mode": "auto"}},
		{"change it", map[string]any{"mode": "off"}},
		{"set every member", map[string]any{"mode": "custom", "excluded_network_ids": []any{"net-lan", "net-iot"}}},
		{"empty the list", map[string]any{"mode": "custom", "excluded_network_ids": []any{}}},
	})
}

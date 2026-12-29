package unifi

import "testing"

func TestSettingGlobalApWire(t *testing.T) {
	col := settingCollection(settingDoc("global_ap", map[string]any{"ng_tx_power_mode": "auto"}))
	requireSettingWire(t, "global_ap", col, []wireStep{
		{"adopt the section with one member", map[string]any{"na_channel_size": 40}},
		{"change it", map[string]any{"na_channel_size": 80}},
		{"set every member", map[string]any{
			"ap_exclusions":   []any{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:02"},
			"na_channel_size": 80, "na_tx_power": 20, "na_tx_power_mode": "custom",
			"ng_channel_size": 20, "ng_tx_power": 10, "ng_tx_power_mode": "custom",
		}},
		// The channel sizes and power modes reject a zero.
		{"every zero value and empty list", map[string]any{
			"ap_exclusions": []any{}, "na_tx_power": 0, "ng_tx_power": 0,
		}},
	})
}

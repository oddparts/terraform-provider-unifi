package unifi

import "testing"

func TestSettingUswWire(t *testing.T) {
	col := settingCollection(settingDoc("usw", map[string]any{"dhcp_snoop": false}))
	requireSettingWire(t, "usw", col, []wireStep{
		{"adopt the section", map[string]any{"dhcp_snoop": true}},
		{"every zero value", map[string]any{"dhcp_snoop": false}},
		{"change it back", map[string]any{"dhcp_snoop": true}},
	})
}

package unifi

import "testing"

func TestSettingMagicSiteToSiteVpnWire(t *testing.T) {
	col := settingCollection(settingDoc("magic_site_to_site_vpn", map[string]any{"enabled": false}))
	requireSettingWire(t, "magic_site_to_site_vpn", col, []wireStep{
		{"adopt the section", map[string]any{"enabled": true}},
		{"every zero value", map[string]any{"enabled": false}},
		{"change it back", map[string]any{"enabled": true}},
	})
}

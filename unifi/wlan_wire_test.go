package unifi

import (
	"maps"
	"testing"
)

func merged(base, extra map[string]any) map[string]any {
	out := maps.Clone(base)
	maps.Copy(out, extra)
	return out
}

func wlanCollection() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/wlanconf", v1: true}
}

func apGroupCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/apgroups", docs: []map[string]any{
		{"_id": "aaaaaaaaaaaaaaaaaaaaaaa1", "name": "first", "device_macs": []any{}},
		{
			"_id": "aaaaaaaaaaaaaaaaaaaaaaa2", "name": "All APs", "attr_hidden_id": "default",
			"attr_no_delete": true, "device_macs": []any{},
		},
	}}
}

func wlanBase() map[string]any {
	return map[string]any{"name": "lab", "security": "wpapsk", "user_group_id": "ug1", "network_id": "net1"}
}

func TestWLANWire(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	with := func(extra map[string]any) map[string]any { return merged(wlanBase(), extra) }
	requireWire(t, "wlan", c, r, []wireStep{
		{"create with a plain passphrase", with(map[string]any{"passphrase": "correct-horse"})},
		{"change one attribute", with(map[string]any{"passphrase": "correct-horse", "hide_ssid": true})},
		{"set every hook-shaped attribute", with(map[string]any{
			"passphrase":                     "battery-staple",
			"wlan_band":                      "5g",
			"wlan_bands":                     []any{"5g"},
			"minimum_data_rate_2g_kbps":      6000,
			"mac_filter":                     map[string]any{"enabled": true, "policy": "allow", "list": []any{"aa:bb:cc:dd:ee:ff"}},
			"private_preshared_keys_enabled": true,
			"private_preshared_keys":         []any{map[string]any{"network_id": "net1", "password": "ppsk-secret"}},
			"schedule": []any{map[string]any{
				"day_of_week": "mon", "start_hour": 8, "start_minute": 30, "duration": "2h0m0s", "name": "early",
			}},
			"vlan": 20, "vlan_enabled": true, "dtim_mode": "custom", "dtim_na": 3,
			"roaming_assistant_na_enabled": true, "roaming_assistant_na_rssi": -70,
			"bc_filter_list": []any{"aa:bb:cc:dd:ee:01"}, "radius_profile_id": "rad1",
		})},
	})
}

func TestWLANWriteOnlyWire(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	with := func(extra map[string]any) map[string]any { return merged(wlanBase(), extra) }
	requireWire(t, "wlan_write_only", c, r, []wireStep{
		{"create", with(map[string]any{"passphrase_wo": "correct-horse", "passphrase_wo_version": 1})},
		{"change another attribute", with(map[string]any{
			"passphrase_wo": "correct-horse", "passphrase_wo_version": 1, "hide_ssid": true,
		})},
		{"rotate", with(map[string]any{
			"passphrase_wo": "battery-staple", "passphrase_wo_version": 2, "hide_ssid": true,
		})},
	})
}

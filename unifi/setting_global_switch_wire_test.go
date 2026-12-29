package unifi

import "testing"

func TestSettingGlobalSwitchWire(t *testing.T) {
	col := settingCollection(settingDoc("global_switch", map[string]any{"stp_version": "rstp"}))
	acl := func(source string, destinations ...any) map[string]any {
		return map[string]any{"source_network": source, "destination_networks": append([]any{}, destinations...)}
	}
	all := map[string]any{
		"acl_l3_isolation":                []any{acl("net-lan", "net-iot")},
		"auto_stp_edge_detection_enabled": true, "dhcp_snoop": true,
		"dot1x_fallback_networkconf_id": "net-guest", "dot1x_portctrl_enabled": true,
		"flood_known_protocols": true, "flowctrl_enabled": true,
		"forward_unknown_mcast_router_ports": true, "jumboframe_enabled": true,
		"link_debounce": 100, "poe_staging_delay_msec": 400, "radiusprofile_id": "radius-lab",
		"stp_version": "stp", "switch_exclusions": []any{"aa:bb:cc:dd:ee:01"},
	}
	with := func(acls ...any) map[string]any {
		return merged(all, map[string]any{"acl_l3_isolation": append([]any{}, acls...)})
	}
	requireSettingWire(t, "global_switch", col, []wireStep{
		{"adopt the section with one member", map[string]any{"dhcp_snoop": true}},
		{"change it", map[string]any{"dhcp_snoop": false}},
		{"set every member", all},
		{"add an isolation rule", with(acl("net-lan", "net-iot"), acl("net-guest", "net-lan", "net-iot"))},
		{"change an isolation rule", with(acl("net-lan", "net-guest"), acl("net-guest", "net-lan", "net-iot"))},
		{"empty a rule's destinations", with(acl("net-lan"), acl("net-guest", "net-lan"))},
		{"remove an isolation rule", with(acl("net-guest", "net-lan"))},
		// stp_version rejects an empty string.
		{"every zero value and empty list", map[string]any{
			"acl_l3_isolation": []any{}, "auto_stp_edge_detection_enabled": false, "dhcp_snoop": false,
			"dot1x_fallback_networkconf_id": "", "dot1x_portctrl_enabled": false,
			"flood_known_protocols": false, "flowctrl_enabled": false,
			"forward_unknown_mcast_router_ports": false, "jumboframe_enabled": false,
			"link_debounce": 0, "poe_staging_delay_msec": 0, "radiusprofile_id": "",
			"switch_exclusions": []any{},
		}},
	})
}

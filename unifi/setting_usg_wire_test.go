package unifi

import "testing"

func TestSettingUsgWire(t *testing.T) {
	col := settingCollection(
		settingDoc("usg", map[string]any{"mss_clamp": "auto"}),
		settingDoc("usg_geo", map[string]any{"ip_filtering": map[string]any{
			"action": "block", "countries": "AQ", "enabled": false, "traffic_direction": "both",
		}}),
	)
	bools := []string{
		"broadcast_ping", "ftp_module", "gre_module", "h323_module", "offload_accounting",
		"offload_l2_blocking", "offload_sch", "pptp_module", "receive_redirects", "send_redirects",
		"sip_module", "syn_cookies", "tftp_module", "unbind_wan_monitors", "upnp_enabled",
		"upnp_nat_pmp_enabled", "upnp_secure_mode",
	}
	timeouts := []string{
		"icmp_timeout", "other_timeout", "tcp_close_timeout", "tcp_close_wait_timeout",
		"tcp_established_timeout", "tcp_fin_wait_timeout", "tcp_last_ack_timeout", "tcp_syn_recv_timeout",
		"tcp_syn_sent_timeout", "tcp_time_wait_timeout", "udp_other_timeout", "udp_stream_timeout",
	}
	fill := func(on bool, timeout string, extra map[string]any) map[string]any {
		out := map[string]any{}
		for _, name := range bools {
			out[name] = on
		}
		for _, name := range timeouts {
			out[name] = timeout
		}
		return merged(out, extra)
	}
	dns := map[string]any{
		"domain": "lab.example", "primary_dns_server": "10.0.0.53",
		"secondary_dns_server": "10.0.0.54", "setting_preference": "manual",
	}
	geo := map[string]any{
		"geo_ip_filtering_block": "allow", "geo_ip_filtering_countries": "NZ,AU",
		"geo_ip_filtering_enabled": true, "geo_ip_filtering_traffic_direction": "ingress",
	}
	all := fill(true, "1m30s", merged(geo, map[string]any{
		"dns_verification": dns, "mss_clamp": "custom",
		"timeout_setting_preference": "manual", "upnp_wan_interface": "WAN2",
	}))
	with := func(extra map[string]any) map[string]any { return merged(all, extra) }
	requireSettingWire(t, "usg", col, []wireStep{
		{"adopt the section with one member", map[string]any{"broadcast_ping": true}},
		{"change it", map[string]any{"broadcast_ping": false}},
		{"set one geo member", map[string]any{"geo_ip_filtering_enabled": true}},
		{"set every member", all},
		{"change the DNS verification block", with(map[string]any{
			"dns_verification": merged(dns, map[string]any{"domain": "other.example"}),
		})},
		{"DNS verification block with one member", with(map[string]any{
			"dns_verification": map[string]any{"setting_preference": "auto"},
		})},
		{"remove the DNS verification block", fill(true, "1m30s", merged(geo, map[string]any{
			"mss_clamp": "custom", "timeout_setting_preference": "manual", "upnp_wan_interface": "WAN2",
		}))},
		// The enumerated strings and upnp_wan_interface reject an empty string.
		{"every zero value", fill(false, "0s", map[string]any{
			"geo_ip_filtering_enabled": false, "geo_ip_filtering_countries": "",
			"dns_verification": map[string]any{
				"domain": "", "primary_dns_server": "", "secondary_dns_server": "",
			},
		})},
	})
}

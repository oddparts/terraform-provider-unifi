package unifi

import "testing"

func TestSettingIpsWire(t *testing.T) {
	col := settingCollection(
		settingDoc("ips", map[string]any{"ips_mode": "ids"}),
		settingDoc("ips_suppression", map[string]any{"alerts": []any{}, "whitelist": []any{}}),
	)
	tracking := func(direction, mode, value string) map[string]any {
		return map[string]any{"direction": direction, "mode": mode, "value": value}
	}
	allow := func(direction, mode, value string) map[string]any { return tracking(direction, mode, value) }
	alert := func(id int, rules ...any) map[string]any {
		return map[string]any{
			"category": "emerging-scan", "gid": 1, "id": id, "signature": "ET SCAN example",
			"type": "track", "tracking": append([]any{}, rules...),
		}
	}
	honeypot := func(address string) map[string]any {
		return map[string]any{"ip_address": address, "network_id": "net-lan", "version": "v4"}
	}
	source := tracking("src", "ip", "10.0.0.9")
	all := map[string]any{
		"advanced_filtering_preference": "manual", "content_filtering_blocking_page_enabled": true,
		"enabled_categories": []any{"emerging-dns", "tor"}, "enabled_networks": []any{"net-lan"},
		"honeypot": []any{honeypot("10.0.0.250")}, "honeypot_enabled": true, "ips_mode": "ips",
		"memory_optimized": true, "restrict_torrents": true,
		"suppression_alerts":    []any{alert(2000001, source)},
		"suppression_whitelist": []any{allow("src", "ip", "10.0.0.10")},
	}
	with := func(extra map[string]any) map[string]any { return merged(all, extra) }
	requireSettingWire(t, "ips", col, []wireStep{
		{"adopt the section with one member", map[string]any{"ips_mode": "ips"}},
		{"change it", map[string]any{"ips_mode": "ipsInline"}},
		{"set every member", all},
		{"add to each nested list", with(map[string]any{
			"honeypot":           []any{honeypot("10.0.0.250"), honeypot("10.0.0.251")},
			"suppression_alerts": []any{alert(2000001, source), alert(2000002)},
			"suppression_whitelist": []any{
				allow("src", "ip", "10.0.0.10"), allow("both", "subnet", "10.1.0.0/24"),
			},
		})},
		{"add a tracking rule", with(map[string]any{
			"suppression_alerts": []any{alert(2000001, source, tracking("dest", "network", "net-iot"))},
		})},
		{"change a tracking rule", with(map[string]any{
			"suppression_alerts": []any{alert(2000001, source, tracking("both", "subnet", "10.2.0.0/24"))},
		})},
		{"remove a tracking rule", with(map[string]any{"suppression_alerts": []any{alert(2000001, source)}})},
		{"change an element of each nested list", with(map[string]any{
			"honeypot":              []any{honeypot("10.0.0.252")},
			"suppression_whitelist": []any{allow("dest", "ip", "10.0.0.11")},
		})},
		{"an alert with no members", with(map[string]any{"suppression_alerts": []any{map[string]any{}}})},
		{"an alert with zero numbers and no tracking", with(map[string]any{
			"suppression_alerts": []any{map[string]any{"gid": 0, "id": 0, "tracking": []any{}}},
		})},
		// advanced_filtering_preference and ips_mode reject an empty string.
		{"every zero value and empty list", map[string]any{
			"content_filtering_blocking_page_enabled": false, "enabled_categories": []any{},
			"enabled_networks": []any{}, "honeypot": []any{}, "honeypot_enabled": false,
			"memory_optimized": false, "restrict_torrents": false,
			"suppression_alerts": []any{}, "suppression_whitelist": []any{},
		}},
		{"change the section without the suppression lists", map[string]any{"ips_mode": "disabled"}},
	})
}

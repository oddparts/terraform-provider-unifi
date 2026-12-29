package unifi

import "testing"

func TestSettingIgmpSnoopingWire(t *testing.T) {
	col := settingCollection(settingDoc("igmp_snooping", map[string]any{"querier_mode": "OFF"}))
	querier := func(mac, address string, interval int) map[string]any {
		return map[string]any{
			"mac": mac, "network_id": "net-lan", "querier_address": address, "query_interval": interval,
		}
	}
	first := querier("aa:bb:cc:dd:ee:01", "10.0.0.2", 60)
	second := querier("aa:bb:cc:dd:ee:02", "10.0.0.3", 90)
	all := map[string]any{
		"auto_unknown_traffic_handling": true, "enabled": true, "failover_querier": "aa:bb:cc:dd:ee:02",
		"fastleave_for_network_ids": []any{"net-lan"}, "flood_known_protocols": true,
		"flood_unknown_multicast_for_network_ids": []any{"net-iot"},
		"forward_unknown_mcast_router_ports":      true, "network_ids": []any{"net-lan", "net-iot"},
		"primary_querier": "aa:bb:cc:dd:ee:01", "querier_addresses": []any{first},
		"querier_mode": "CUSTOM", "querier_subscription_mode": "CUSTOM",
		"querier_switches":  []any{"aa:bb:cc:dd:ee:01"},
		"subscription_mode": "CUSTOM", "switches": []any{"aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:02"},
	}
	with := func(queriers ...any) map[string]any {
		return merged(all, map[string]any{"querier_addresses": append([]any{}, queriers...)})
	}
	requireSettingWire(t, "igmp_snooping", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", all},
		{"add a querier address", with(first, second)},
		{"change a querier address", with(querier("aa:bb:cc:dd:ee:01", "10.0.0.4", 120), second)},
		{"remove a querier address", with(second)},
		// The modes and query_interval reject a zero.
		{"every zero value and empty list", map[string]any{
			"auto_unknown_traffic_handling": false, "enabled": false, "failover_querier": "",
			"fastleave_for_network_ids": []any{}, "flood_known_protocols": false,
			"flood_unknown_multicast_for_network_ids": []any{},
			"forward_unknown_mcast_router_ports":      false, "network_ids": []any{},
			"primary_querier": "", "querier_addresses": []any{}, "querier_mode": "OFF",
			"querier_switches": []any{}, "switches": []any{},
		}},
	})
}

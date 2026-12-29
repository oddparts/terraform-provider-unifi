package unifi

import "testing"

func firewallRuleBase() map[string]any {
	return map[string]any{"name": "allow-lab", "action": "accept", "ruleset": "LAN_IN", "rule_index": 2000}
}

func firewallRuleFull() map[string]any {
	return merged(firewallRuleBase(), map[string]any{
		"dst_address": "10.0.1.0/24", "dst_address_ipv6": "2001:db8:1::/64",
		"dst_firewall_group_ids": []any{"5f0000000000000000000001"},
		"dst_network_id":         "5f0000000000000000000002", "dst_network_type": "ADDRv4", "dst_port": "443",
		"enabled": true, "icmp_typename": "echo-request", "icmp_v6_typename": "echo-reply",
		"ip_sec": "match-ipsec", "logging": true, "protocol": "tcp", "protocol_match_excepted": true,
		"protocol_v6": "udp", "setting_preference": "manual",
		"src_address": "10.0.2.0/24", "src_address_ipv6": "2001:db8:2::/64",
		"src_firewall_group_ids": []any{"5f0000000000000000000003"},
		"src_mac":                "00:00:5e:00:53:01", "src_network_id": "5f0000000000000000000004",
		"src_network_type": "ADDRv4", "src_port": "1024-2048",
		"state_established": true, "state_invalid": true, "state_new": true, "state_related": true,
	})
}

func firewallRuleZero() map[string]any {
	return merged(firewallRuleBase(), map[string]any{
		"dst_address": "", "dst_address_ipv6": "", "dst_firewall_group_ids": []any{}, "dst_network_id": "",
		"dst_port": "", "enabled": false, "icmp_typename": "", "icmp_v6_typename": "", "logging": false,
		"protocol": "", "protocol_match_excepted": false, "protocol_v6": "",
		"src_address": "", "src_address_ipv6": "", "src_firewall_group_ids": []any{},
		"src_network_id": "", "src_port": "",
		"state_established": false, "state_invalid": false, "state_new": false, "state_related": false,
	})
}

func firewallRuleTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_firewall_rule", collection: "firewallrule",
		base: firewallRuleBase(), full: firewallRuleFull(),
		change: map[string]any{"action": "drop"}, wire: "action", stored: "reject",
	}
}

func TestFirewallRuleWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "firewallrule"))
	r := newWireResource(t, c.url, "unifi_firewall_rule")
	requireWire(t, "firewall_rule", c, r, []wireStep{
		{"create with only the required attributes", firewallRuleBase()},
		{"change one attribute", merged(firewallRuleBase(), map[string]any{"action": "drop"})},
		{"set every optional attribute", firewallRuleFull()},
		{"every zero, false and empty set", firewallRuleZero()},
	})
}

func TestFirewallRuleWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "firewallrule"))
	r := newWireResource(t, c.url, "unifi_firewall_rule")
	full := merged(firewallRuleFull(), map[string]any{"site": "branch"})
	requireWire(t, "firewall_rule_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"rule_index": 4000})},
	})
}

func TestFirewallRuleWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "firewallrule"))
	r := newWireResource(t, c.url, "unifi_firewall_rule")
	requireWire(t, "firewall_rule_zero", c, r, []wireStep{
		{"create with every zero, false and empty set", firewallRuleZero()},
	})
}

func TestFirewallRuleTraps(t *testing.T) {
	trap := firewallRuleTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, firewallRuleZero())
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	for attr, wire := range map[string]string{
		"dst_address": "dst_address", "dst_address_ipv6": "dst_address_ipv6",
		"dst_firewall_group_ids": "dst_firewallgroup_ids", "dst_network_id": "dst_networkconf_id",
		"dst_port": "dst_port", "icmp_typename": "icmp_typename", "icmp_v6_typename": "icmpv6_typename",
		"ip_sec": "ipsec", "protocol": "protocol", "protocol_v6": "protocol_v6",
		"src_address": "src_address", "src_address_ipv6": "src_address_ipv6",
		"src_firewall_group_ids": "src_firewallgroup_ids", "src_mac": "src_mac_address",
		"src_network_id": "src_networkconf_id", "src_port": "src_port",
	} {
		t.Run("a removed "+attr+" is cleared", func(t *testing.T) {
			trap.requireCleared(t, merged(trap.base, map[string]any{attr: trap.full[attr]}), trap.base, wire)
		})
	}
}

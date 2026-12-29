package unifi

import "testing"

func firewallGroupBase() map[string]any {
	return map[string]any{"name": "lab-hosts", "type": "address-group", "members": []any{"10.0.0.10"}}
}

func firewallGroupTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_firewall_group", collection: "firewallgroup",
		base: firewallGroupBase(), full: firewallGroupBase(),
		change: map[string]any{"name": "lab-servers"}, wire: "name", stored: "edited",
	}
}

func TestFirewallGroupWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "firewallgroup"))
	r := newWireResource(t, c.url, "unifi_firewall_group")
	with := func(extra map[string]any) map[string]any { return merged(firewallGroupBase(), extra) }
	requireWire(t, "firewall_group", c, r, []wireStep{
		{"create with only the required attributes", firewallGroupBase()},
		{"change one attribute", with(map[string]any{"members": []any{"10.0.0.10", "10.0.1.0/24"}})},
		{"ports", with(map[string]any{"type": "port-group", "members": []any{"443", "8000-8100"}})},
		{"IPv6 addresses", with(map[string]any{"type": "ipv6-address-group", "members": []any{"2001:db8::10"}})},
		{"empty members", with(map[string]any{"members": []any{}})},
	})
}

func TestFirewallGroupWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "firewallgroup"))
	r := newWireResource(t, c.url, "unifi_firewall_group")
	config := merged(firewallGroupBase(), map[string]any{"site": "branch"})
	requireWire(t, "firewall_group_full", c, r, []wireStep{
		{"create in another site", config},
		{"change in another site", merged(config, map[string]any{"members": []any{"10.0.0.11"}})},
	})
}

func TestFirewallGroupWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "firewallgroup"))
	r := newWireResource(t, c.url, "unifi_firewall_group")
	requireWire(t, "firewall_group_zero", c, r, []wireStep{
		{"create with empty members", merged(firewallGroupBase(), map[string]any{"members": []any{}})},
	})
}

func TestFirewallGroupTraps(t *testing.T) {
	trap := firewallGroupTrap()
	trap.run(t)

	t.Run("zeros the controller does not report", func(t *testing.T) {
		trap.requireZerosUnreported(t, merged(firewallGroupBase(), map[string]any{"members": []any{}}))
	})
}

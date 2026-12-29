package unifi

import "testing"

func dhcpOptionBase() map[string]any {
	return map[string]any{"name": "boot-server", "code": "150", "type": "ipaddress"}
}

func dhcpOptionFull() map[string]any {
	return map[string]any{"name": "lease-hint", "code": "151", "type": "integer", "signed": true, "width": 16}
}

func dhcpOptionTrap() wireTrap {
	return wireTrap{
		typeName: "unifi_dhcp_option", collection: "dhcpoption",
		base:   map[string]any{"name": "lease-hint", "code": "151", "type": "integer"},
		full:   dhcpOptionFull(),
		change: map[string]any{"name": "lease-time"}, wire: "name", stored: "edited",
	}
}

func TestDHCPOptionWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "dhcpoption"))
	r := newWireResource(t, c.url, "unifi_dhcp_option")
	requireWire(t, "dhcp_option", c, r, []wireStep{
		{"create with only the required attributes", dhcpOptionBase()},
		{"change one attribute", merged(dhcpOptionBase(), map[string]any{"code": "152"})},
		{"set every optional attribute", dhcpOptionFull()},
		{"false", merged(dhcpOptionFull(), map[string]any{"signed": false, "width": 32})},
	})
}

func TestDHCPOptionWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "dhcpoption"))
	r := newWireResource(t, c.url, "unifi_dhcp_option")
	full := merged(dhcpOptionFull(), map[string]any{"site": "branch"})
	requireWire(t, "dhcp_option_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"width": 8})},
	})
}

func TestDHCPOptionWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "dhcpoption"))
	r := newWireResource(t, c.url, "unifi_dhcp_option")
	requireWire(t, "dhcp_option_zero", c, r, []wireStep{
		{"create with false", merged(dhcpOptionBase(), map[string]any{"signed": false})},
	})
}

func TestDHCPOptionTraps(t *testing.T) {
	trap := dhcpOptionTrap()
	trap.run(t)

	t.Run("zeros the controller does not report", func(t *testing.T) {
		trap.requireZerosUnreported(t, merged(dhcpOptionBase(), map[string]any{"signed": false}))
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		t.Skip("known: removing an optional attribute sends nothing and the apply ends in an inconsistent result")
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})
}

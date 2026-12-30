package unifi

import "testing"

const (
	radiusUserNetworkID = "5f0000000000000000000030"
	radiusUserStaffID   = "5f0000000000000000000031"
)

func radiusUserNetworks() *wireCollection {
	col := restCollection("default", "networkconf")
	col.docs = []map[string]any{{
		"_id": radiusUserNetworkID, "name": "guest", "purpose": "vlan-only",
		"vlan": float64(30), "vlan_enabled": true,
	}, {
		"_id": radiusUserStaffID, "name": "staff", "purpose": "vlan-only",
		"vlan": float64(31), "vlan_enabled": true,
	}}
	return col
}

func radiusUserBase() map[string]any {
	return map[string]any{"name": "printer", "password": "correct-horse"}
}

func radiusUserFull() map[string]any {
	return merged(radiusUserBase(), map[string]any{
		"network_id": radiusUserNetworkID, "vlan": 20,
		"tunnel_config_type": "802.1x", "tunnel_type": 13, "tunnel_medium_type": 6,
	})
}

func radiusUserTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_radius_user", collection: "account", base: radiusUserBase(),
		full: merged(radiusUserBase(), map[string]any{
			"vlan": 20, "tunnel_config_type": "802.1x", "tunnel_type": 13, "tunnel_medium_type": 6,
		}),
		change: map[string]any{"name": "scanner"}, wire: "name", stored: "edited",
	}
}

func TestRadiusUserWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "account"), radiusUserNetworks())
	r := newWireResource(t, c.url, "unifi_radius_user")
	with := func(extra map[string]any) map[string]any { return merged(radiusUserFull(), extra) }
	requireWire(t, "radius_user", c, r, []wireStep{
		{"create with only the required attributes", radiusUserBase()},
		{"change one attribute", merged(radiusUserBase(), map[string]any{"password": "battery-staple"})},
		{"set every optional attribute", radiusUserFull()},
		{"custom tunnel", with(map[string]any{"tunnel_config_type": "custom", "tunnel_type": 1})},
		{"empty strings", with(map[string]any{"network_id": "", "password": ""})},
	})
}

func TestRadiusUserWireNetworkVLAN(t *testing.T) {
	c := newWireController(t, restCollection("default", "account"), radiusUserNetworks())
	r := newWireResource(t, c.url, "unifi_radius_user")
	// The site is named because the lookup fails without it on create.
	config := merged(radiusUserBase(), map[string]any{"network_id": radiusUserNetworkID, "site": "default"})
	requireWire(t, "radius_user_network", c, r, []wireStep{
		{"create taking the VLAN from the network", config},
		{"change another attribute", merged(config, map[string]any{"name": "scanner"})},
		{"move to another network", merged(config, map[string]any{"name": "scanner", "network_id": radiusUserStaffID})},
		{"override the VLAN", merged(config, map[string]any{"name": "scanner", "vlan": 40})},
	})
}

func TestRadiusUserWireOtherSite(t *testing.T) {
	networks := radiusUserNetworks()
	networks.path = "/api/s/branch/rest/networkconf"
	c := newWireController(t, restCollection("branch", "account"), networks)
	r := newWireResource(t, c.url, "unifi_radius_user")
	full := merged(radiusUserFull(), map[string]any{"site": "branch"})
	requireWire(t, "radius_user_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"vlan": 21})},
	})
}

func TestRadiusUserWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "account"))
	r := newWireResource(t, c.url, "unifi_radius_user")
	requireWire(t, "radius_user_zero", c, r, []wireStep{
		{"create with empty strings", map[string]any{"name": "printer", "password": "", "network_id": ""}},
	})
}

func TestRadiusUserTraps(t *testing.T) {
	trap := radiusUserTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, merged(trap.base, map[string]any{"network_id": ""}))
	})

	t.Run("a network's VLAN is taken in the default site", func(t *testing.T) {
		c := newWireController(t, restCollection("default", "account"), radiusUserNetworks())
		r := newWireResource(t, c.url, "unifi_radius_user")
		r.apply(t, merged(trap.base, map[string]any{"network_id": radiusUserNetworkID}))
		r.requireAttr(t, "vlan", 30)
	})

	t.Run("a new network brings its VLAN", func(t *testing.T) {
		c := newWireController(t, restCollection("default", "account"), radiusUserNetworks())
		r := newWireResource(t, c.url, "unifi_radius_user")
		config := merged(trap.base, map[string]any{"network_id": radiusUserNetworkID, "site": "default"})
		r.apply(t, config)
		r.apply(t, merged(config, map[string]any{"network_id": radiusUserStaffID}))
		r.requireAttr(t, "vlan", 31)
	})

	t.Run("a new network without a VLAN takes the old one away", func(t *testing.T) {
		networks := radiusUserNetworks()
		delete(networks.docs[1], "vlan")
		col := restCollection("default", "account")
		c := newWireController(t, col, networks)
		r := newWireResource(t, c.url, "unifi_radius_user")
		config := merged(trap.base, map[string]any{"network_id": radiusUserNetworkID})
		r.apply(t, config)
		r.apply(t, merged(config, map[string]any{"network_id": radiusUserStaffID}))
		if got := col.docs[0]["vlan"]; got != float64(0) {
			t.Errorf("vlan = %v, want 0", got)
		}
	})

	t.Run("a removed network takes its VLAN away", func(t *testing.T) {
		col := restCollection("default", "account")
		c := newWireController(t, col, radiusUserNetworks())
		r := newWireResource(t, c.url, "unifi_radius_user")
		r.apply(t, merged(trap.base, map[string]any{"network_id": radiusUserNetworkID}))
		r.apply(t, trap.base)
		if got := col.docs[0]["vlan"]; got != float64(0) {
			t.Errorf("vlan = %v, want 0", got)
		}
		r.requireNoChanges(t, trap.base)
	})

	t.Run("a withheld password is kept", func(t *testing.T) {
		col, _, r := trap.start(t)
		col.answer = func(doc map[string]any) { delete(doc, "x_password") }
		r.apply(t, trap.base)
		r.requireNoChanges(t, trap.base)
		r.requireAttr(t, "password", "correct-horse")
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	t.Run("a removed network_id is cleared", func(t *testing.T) {
		col := restCollection("default", "account")
		c := newWireController(t, col, radiusUserNetworks())
		r := newWireResource(t, c.url, "unifi_radius_user")
		config := merged(trap.base, map[string]any{"vlan": 20})
		r.apply(t, merged(config, map[string]any{"network_id": radiusUserNetworkID}))
		r.apply(t, config)
		if got := col.docs[0]["networkconf_id"]; got != "" {
			t.Errorf("networkconf_id = %v after removing it, want \"\"", got)
		}
		r.requireNoChanges(t, config)
	})
}

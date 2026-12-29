package unifi

import "testing"

func staticRouteBase() map[string]any {
	return map[string]any{"name": "to-lab", "type": "nexthop-route", "network": "10.20.0.0/16", "distance": 1}
}

func staticRouteFull() map[string]any {
	return merged(staticRouteBase(), map[string]any{
		"next_hop": "10.0.0.254", "enabled": true, "gateway_type": "switch",
		"gateway_device": "00:00:5e:00:53:01",
	})
}

func staticRouteInterface() map[string]any {
	return merged(staticRouteBase(), map[string]any{"type": "interface-route", "interface": "WAN2"})
}

func staticRouteTrap() wireTrap {
	return wireTrap{
		typeName: "unifi_static_route", collection: "routing",
		base: staticRouteBase(), full: staticRouteFull(),
		change: map[string]any{"distance": 5}, wire: "static-route_distance", stored: 9,
	}
}

func TestStaticRouteWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "routing"))
	r := newWireResource(t, c.url, "unifi_static_route")
	requireWire(t, "static_route", c, r, []wireStep{
		{"create with only the required attributes", staticRouteBase()},
		{"change one attribute", merged(staticRouteBase(), map[string]any{"distance": 5})},
		{"set every optional next-hop attribute", staticRouteFull()},
		{"false", merged(staticRouteFull(), map[string]any{"enabled": false, "gateway_type": "default"})},
		{"become an interface route", staticRouteInterface()},
		{"become a blackhole", merged(staticRouteBase(), map[string]any{"type": "blackhole"})},
	}, "become an interface route", "become a blackhole")
}

func TestStaticRouteWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "routing"))
	r := newWireResource(t, c.url, "unifi_static_route")
	full := merged(staticRouteFull(), map[string]any{"site": "branch"})
	requireWire(t, "static_route_full", c, r, []wireStep{
		{"create with every optional next-hop attribute", full},
		{"change in another site", merged(full, map[string]any{"next_hop": "10.0.0.253"})},
	})
}

func TestStaticRouteInterfaceWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "routing"))
	r := newWireResource(t, c.url, "unifi_static_route")
	requireWire(t, "static_route_interface", c, r, []wireStep{
		{"create an interface route", staticRouteInterface()},
		{"change the interface", merged(staticRouteInterface(), map[string]any{"interface": "WAN1"})},
		{"empty interface", merged(staticRouteInterface(), map[string]any{"interface": "", "enabled": false})},
	}, "empty interface")
}

func TestStaticRouteWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "routing"))
	r := newWireResource(t, c.url, "unifi_static_route")
	requireWire(t, "static_route_zero", c, r, []wireStep{
		{"create a disabled blackhole", merged(staticRouteBase(), map[string]any{
			"type": "blackhole", "enabled": false,
		})},
	})
}

func TestStaticRouteTraps(t *testing.T) {
	trap := staticRouteTrap()
	trap.run(t)

	t.Run("zeros the controller does not report", func(t *testing.T) {
		trap.requireZerosUnreported(t, merged(staticRouteBase(), map[string]any{"enabled": false}))
	})

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		t.Skip("known: a configured empty value or zero reads back as null, so it plans again forever")
		trap.requirePlansNothing(t, merged(staticRouteInterface(), map[string]any{"interface": ""}))
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		t.Skip("known: removing an optional attribute sends nothing and the apply ends in an inconsistent result")
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	t.Run("a change of route type", func(t *testing.T) {
		t.Skip("known: the old type's next_hop stays in the controller and the apply ends in an inconsistent result")
		trap.requireRemovalHandled(t, merged(trap.base, map[string]any{"next_hop": "10.0.0.254"}), staticRouteInterface())
	})
}

package unifi

import "testing"

const dynamicDNSCollection = "dynamicdns" //nolint:misspell // the controller's name for it

func dynamicDNSBase() map[string]any {
	return map[string]any{"host_name": "lab.example.com", "service": "dyndns"}
}

func dynamicDNSFull() map[string]any {
	return merged(dynamicDNSBase(), map[string]any{
		"interface": "wan2", "login": "lab", "password": "correct-horse", "server": "members.example.net",
	})
}

func dynamicDNSTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_dynamic_dns", collection: dynamicDNSCollection, base: dynamicDNSBase(), full: dynamicDNSFull(),
		change: map[string]any{"host_name": "branch.example.com"}, wire: "host_name", stored: "edited.example.com",
	}
}

// service and interface replace the resource, so no step changes them, and
// the schema refuses every empty string.
func TestDynamicDNSWire(t *testing.T) {
	c := newWireController(t, restCollection("default", dynamicDNSCollection))
	r := newWireResource(t, c.url, "unifi_dynamic_dns")
	with := func(extra map[string]any) map[string]any { return merged(dynamicDNSBase(), extra) }
	requireWire(t, "dynamic_dns", c, r, []wireStep{
		{"create with only the required attributes", dynamicDNSBase()},
		{"change one attribute", with(map[string]any{"host_name": "branch.example.com"})},
		{"set every mutable optional attribute", with(map[string]any{
			"login": "lab", "password": "correct-horse", "server": "members.example.net",
		})},
	})
}

func TestDynamicDNSWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", dynamicDNSCollection))
	r := newWireResource(t, c.url, "unifi_dynamic_dns")
	full := merged(dynamicDNSFull(), map[string]any{"site": "branch"})
	requireWire(t, "dynamic_dns_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"password": "battery-staple"})},
	})
}

func TestDynamicDNSTraps(t *testing.T) {
	trap := dynamicDNSTrap()
	trap.run(t)

	t.Run("a withheld password is kept", func(t *testing.T) {
		col, _, r := trap.start(t)
		col.answer = func(doc map[string]any) { delete(doc, "x_password") }
		r.apply(t, trap.full)
		r.requireNoChanges(t, trap.full)
		r.requireAttr(t, "password", "correct-horse")
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	t.Run("a removed server is cleared", func(t *testing.T) {
		trap.requireCleared(t, merged(trap.base, map[string]any{"server": "members.example.net"}), trap.base, "server")
	})
}

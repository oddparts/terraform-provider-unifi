package unifi

import "testing"

func hotspotOpBase() map[string]any {
	return map[string]any{"name": "frontdesk", "password": "correct-horse"}
}

func hotspotOpTrap() wireTrap {
	return wireTrap{
		typeName: "unifi_hotspot_op", collection: "hotspotop",
		base: hotspotOpBase(), full: merged(hotspotOpBase(), map[string]any{"note": "lobby desk"}),
		change: map[string]any{"name": "nightdesk"}, wire: "name", stored: "edited",
	}
}

func TestHotspotOpWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "hotspotop"))
	r := newWireResource(t, c.url, "unifi_hotspot_op")
	with := func(extra map[string]any) map[string]any { return merged(hotspotOpBase(), extra) }
	requireWire(t, "hotspot_op", c, r, []wireStep{
		{"create with only the required attributes", hotspotOpBase()},
		{"change one attribute", with(map[string]any{"password": "battery-staple"})},
		{"set every optional attribute", with(map[string]any{"password": "battery-staple", "note": "lobby desk"})},
		{"empty note", with(map[string]any{"password": "battery-staple", "note": ""})},
	}, "empty note")
}

func TestHotspotOpWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "hotspotop"))
	r := newWireResource(t, c.url, "unifi_hotspot_op")
	full := merged(hotspotOpBase(), map[string]any{"note": "lobby desk", "site": "branch"})
	requireWire(t, "hotspot_op_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"note": "back office"})},
	})
}

func TestHotspotOpWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "hotspotop"))
	r := newWireResource(t, c.url, "unifi_hotspot_op")
	requireWire(t, "hotspot_op_zero", c, r, []wireStep{
		{"create with every zero value", merged(hotspotOpBase(), map[string]any{"note": ""})},
	}, "create with every zero value")
}

func TestHotspotOpTraps(t *testing.T) {
	trap := hotspotOpTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		t.Skip("known: a configured empty value or zero reads back as null, so it plans again forever")
		trap.requirePlansNothing(t, merged(trap.base, map[string]any{"note": ""}))
	})

	t.Run("a withheld password is kept", func(t *testing.T) {
		col, _, r := trap.start(t)
		col.answer = func(doc map[string]any) { delete(doc, "x_password") }
		r.apply(t, trap.base)
		r.requireNoChanges(t, trap.base)
		r.requireAttr(t, "password", "correct-horse")
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		t.Skip("known: removing an optional attribute sends nothing and the apply ends in an inconsistent result")
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})
}

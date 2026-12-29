package unifi

import "testing"

func dpiGroupBase() map[string]any { return map[string]any{"name": "streaming"} }

func dpiGroupFull() map[string]any {
	return merged(dpiGroupBase(), map[string]any{
		"dpiapp_ids": []any{"5f0000000000000000000001", "5f0000000000000000000002"}, "enabled": true,
	})
}

func dpiGroupZero() map[string]any {
	return merged(dpiGroupBase(), map[string]any{"dpiapp_ids": []any{}, "enabled": false})
}

func dpiGroupTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_dpi_group", collection: "dpigroup", base: dpiGroupBase(), full: dpiGroupFull(),
		change: map[string]any{"name": "video"}, wire: "name", stored: "edited",
	}
}

func TestDpiGroupWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "dpigroup"))
	r := newWireResource(t, c.url, "unifi_dpi_group")
	requireWire(t, "dpi_group", c, r, []wireStep{
		{"create with only the required attributes", dpiGroupBase()},
		{"change one attribute", merged(dpiGroupBase(), map[string]any{"enabled": false})},
		{"set every optional attribute", dpiGroupFull()},
		{"false and an empty list", dpiGroupZero()},
	})
}

func TestDpiGroupWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "dpigroup"))
	r := newWireResource(t, c.url, "unifi_dpi_group")
	full := merged(dpiGroupFull(), map[string]any{"site": "branch"})
	requireWire(t, "dpi_group_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"enabled": false})},
	})
}

func TestDpiGroupWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "dpigroup"))
	r := newWireResource(t, c.url, "unifi_dpi_group")
	requireWire(t, "dpi_group_zero", c, r, []wireStep{{"create with false and an empty list", dpiGroupZero()}})
}

func TestDpiGroupTraps(t *testing.T) {
	trap := dpiGroupTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, dpiGroupZero())
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	for _, attr := range []string{"dpiapp_ids"} {
		t.Run("a removed "+attr+" is cleared", func(t *testing.T) {
			trap.requireCleared(t, merged(trap.base, map[string]any{attr: trap.full[attr]}), trap.base, attr)
		})
	}
}

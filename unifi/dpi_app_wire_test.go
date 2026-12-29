package unifi

import "testing"

func dpiAppBase() map[string]any { return map[string]any{"name": "block-streaming"} }

func dpiAppFull() map[string]any {
	return merged(dpiAppBase(), map[string]any{
		"apps": []any{262, 2097219}, "cats": []any{4, 8}, "blocked": true, "enabled": true, "log": true,
		"qos_rate_max_down": 20000, "qos_rate_max_up": 5000,
	})
}

func dpiAppZero() map[string]any {
	return merged(dpiAppBase(), map[string]any{
		"apps": []any{}, "cats": []any{}, "blocked": false, "enabled": false, "log": false,
		"qos_rate_max_down": 0, "qos_rate_max_up": 0,
	})
}

func dpiAppTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_dpi_app", collection: "dpiapp", base: dpiAppBase(), full: dpiAppFull(),
		change: map[string]any{"name": "block-video"}, wire: "name", stored: "edited",
	}
}

func TestDpiAppWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "dpiapp"))
	r := newWireResource(t, c.url, "unifi_dpi_app")
	with := func(extra map[string]any) map[string]any { return merged(dpiAppFull(), extra) }
	requireWire(t, "dpi_app", c, r, []wireStep{
		{"create with only the required attributes", dpiAppBase()},
		{"change one attribute", merged(dpiAppBase(), map[string]any{"blocked": true})},
		{"set every optional attribute", dpiAppFull()},
		{"uncapped rates", with(map[string]any{"qos_rate_max_down": -1, "qos_rate_max_up": -1})},
		// The controller refuses 0 and null over a stored rate, so the rates stay.
		{"every false and empty list", merged(dpiAppZero(), map[string]any{"qos_rate_max_down": -1, "qos_rate_max_up": -1})},
	})
}

func TestDpiAppWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "dpiapp"))
	r := newWireResource(t, c.url, "unifi_dpi_app")
	full := merged(dpiAppFull(), map[string]any{"site": "branch"})
	requireWire(t, "dpi_app_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"cats": []any{4}})},
	})
}

func TestDpiAppWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "dpiapp"))
	r := newWireResource(t, c.url, "unifi_dpi_app")
	requireWire(t, "dpi_app_zero", c, r, []wireStep{{"create with every zero, false and empty list", dpiAppZero()}})
}

func TestDpiAppTraps(t *testing.T) {
	trap := dpiAppTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, dpiAppZero())
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	for _, attr := range []string{"apps", "cats"} {
		t.Run("a removed "+attr+" is cleared", func(t *testing.T) {
			trap.requireCleared(t, merged(trap.base, map[string]any{attr: trap.full[attr]}), trap.base, attr)
		})
	}
}

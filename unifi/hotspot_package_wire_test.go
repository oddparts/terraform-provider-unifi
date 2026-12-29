package unifi

import "testing"

func hotspotPackageBase() map[string]any {
	return map[string]any{"name": "free-hour", "trial_duration_minutes": 60}
}

var hotspotPackageFlags = []string{
	"custom_payment_fields_enabled", "limit_overwrite",
	"payment_fields_address_enabled", "payment_fields_address_required",
	"payment_fields_city_enabled", "payment_fields_city_required",
	"payment_fields_country_enabled", "payment_fields_country_required",
	"payment_fields_email_enabled", "payment_fields_email_required",
	"payment_fields_first_name_enabled", "payment_fields_first_name_required",
	"payment_fields_last_name_enabled", "payment_fields_last_name_required",
	"payment_fields_state_enabled", "payment_fields_state_required",
	"payment_fields_zip_enabled", "payment_fields_zip_required",
}

func hotspotPackageWithFlags(value bool, extra map[string]any) map[string]any {
	out := merged(hotspotPackageBase(), extra)
	for _, flag := range hotspotPackageFlags {
		out[flag] = value
	}
	return out
}

func hotspotPackageFull() map[string]any {
	return hotspotPackageWithFlags(true, map[string]any{
		"amount": 4.5, "charged_as": "hour", "currency": "USD", "hours": 24, "index": 1,
		"limit_down": 20000, "limit_up": 5000, "limit_quota": 1024, "trial_reset": 12.5,
	})
}

func hotspotPackageZero() map[string]any {
	return hotspotPackageWithFlags(false, map[string]any{
		"trial_duration_minutes": 0, "amount": 0, "charged_as": "", "hours": 0, "index": 0,
		"limit_down": 0, "limit_up": 0, "limit_quota": 0, "trial_reset": 0,
	})
}

func hotspotPackageTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_hotspot_package", collection: "hotspotpackage",
		base: hotspotPackageBase(), full: hotspotPackageFull(),
		change: map[string]any{"name": "free-day"}, wire: "name", stored: "edited",
	}
}

func TestHotspotPackageWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "hotspotpackage"))
	r := newWireResource(t, c.url, "unifi_hotspot_package")
	requireWire(t, "hotspot_package", c, r, []wireStep{
		{"create with only the required attributes", hotspotPackageBase()},
		{"change one attribute", merged(hotspotPackageBase(), map[string]any{"trial_duration_minutes": 90})},
		{"set every optional attribute", hotspotPackageFull()},
		{"every zero and false", hotspotPackageZero()},
	}, "every zero and false") // also removes currency, which nothing clears
}

func TestHotspotPackageWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "hotspotpackage"))
	r := newWireResource(t, c.url, "unifi_hotspot_package")
	full := merged(hotspotPackageFull(), map[string]any{"site": "branch"})
	requireWire(t, "hotspot_package_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"amount": 9})},
	})
}

func TestHotspotPackageWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "hotspotpackage"))
	r := newWireResource(t, c.url, "unifi_hotspot_package")
	requireWire(t, "hotspot_package_zero", c, r, []wireStep{{"create with every zero and false", hotspotPackageZero()}})
}

func TestHotspotPackageTraps(t *testing.T) {
	trap := hotspotPackageTrap()
	trap.run(t)

	t.Run("a configured empty value plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, hotspotPackageZero())
	})

	t.Run("a removed optional attribute", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})

	for _, attr := range []string{"charged_as", "index", "limit_down", "limit_quota", "limit_up", "trial_reset"} {
		t.Run("a removed "+attr+" is cleared", func(t *testing.T) {
			trap.requireCleared(t, merged(trap.base, map[string]any{attr: trap.full[attr]}), trap.base, attr)
		})
	}
}

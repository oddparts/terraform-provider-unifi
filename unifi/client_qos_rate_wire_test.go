package unifi

import "testing"

func clientQosRateBase() map[string]any { return map[string]any{"name": "guests"} }

func clientQosRateFull() map[string]any {
	return merged(clientQosRateBase(), map[string]any{"qos_rate_max_down": 20000, "qos_rate_max_up": 5000})
}

func clientQosRateTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_client_qos_rate", collection: "usergroup",
		base: clientQosRateBase(), full: clientQosRateFull(),
		change: map[string]any{"name": "visitors"}, wire: "name", stored: "edited",
	}
}

// The schema refuses 0 for both rates; -1, no cap, is the nearest thing.
func TestClientQosRateWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "usergroup"))
	r := newWireResource(t, c.url, "unifi_client_qos_rate")
	requireWire(t, "client_qos_rate", c, r, []wireStep{
		{"create with only the required attributes", clientQosRateBase()},
		{"change one attribute", merged(clientQosRateBase(), map[string]any{"qos_rate_max_down": 10000})},
		{"set every optional attribute", clientQosRateFull()},
		{"uncapped", merged(clientQosRateBase(), map[string]any{"qos_rate_max_down": -1, "qos_rate_max_up": -1})},
	})
}

func TestClientQosRateWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "usergroup"))
	r := newWireResource(t, c.url, "unifi_client_qos_rate")
	full := merged(clientQosRateFull(), map[string]any{"site": "branch"})
	requireWire(t, "client_qos_rate_full", c, r, []wireStep{
		{"create with every optional attribute", full},
		{"change in another site", merged(full, map[string]any{"qos_rate_max_up": 2000})},
	})
}

func TestClientQosRateTraps(t *testing.T) {
	trap := clientQosRateTrap()
	trap.run(t)

	t.Run("removed rates keep what the controller holds", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})
}

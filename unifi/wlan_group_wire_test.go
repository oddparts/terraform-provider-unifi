package unifi

import "testing"

func wlanGroupTrap() patchedResource {
	base := map[string]any{"name": "lab-wlans"}
	return patchedResource{
		typeName: "unifi_wlan_group", collection: "wlangroup", base: base, full: base,
		change: map[string]any{"name": "branch-wlans"}, wire: "name", stored: "edited",
	}
}

func TestWLANGroupWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "wlangroup"))
	r := newWireResource(t, c.url, "unifi_wlan_group")
	requireWire(t, "wlan_group", c, r, []wireStep{
		{"create with only the required attributes", map[string]any{"name": "lab-wlans"}},
		{"change one attribute", map[string]any{"name": "branch-wlans"}},
	})
}

func TestWLANGroupWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "wlangroup"))
	r := newWireResource(t, c.url, "unifi_wlan_group")
	requireWire(t, "wlan_group_site", c, r, []wireStep{
		{"create in another site", map[string]any{"name": "lab-wlans", "site": "branch"}},
		{"change in another site", map[string]any{"name": "branch-wlans", "site": "branch"}},
	})
}

func TestWLANGroupTraps(t *testing.T) { wlanGroupTrap().run(t) }

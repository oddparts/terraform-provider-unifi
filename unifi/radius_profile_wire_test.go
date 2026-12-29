package unifi

import (
	"encoding/json"
	"strings"
	"testing"
)

func radiusProfileBase() map[string]any { return map[string]any{"name": "corp"} }

func radiusProfileServer(ip string, extra map[string]any) map[string]any {
	return merged(map[string]any{"ip": ip, "secret": "correct-horse"}, extra)
}

func radiusProfileFull() map[string]any {
	return merged(radiusProfileBase(), map[string]any{
		"accounting_enabled": true, "interim_update_enabled": true, "interim_update_interval": "10m0s",
		"use_usg_acct_server": true, "use_usg_auth_server": true, "vlan_enabled": true,
		"vlan_wlan_mode": "required",
		"auth_server":    []any{radiusProfileServer("10.0.0.5", map[string]any{"port": 1812})},
		"acct_server":    []any{radiusProfileServer("10.0.0.5", map[string]any{"port": 1813})},
	})
}

func radiusProfileZero() map[string]any {
	return merged(radiusProfileBase(), map[string]any{
		"accounting_enabled": false, "interim_update_enabled": false, "interim_update_interval": "0s",
		"use_usg_acct_server": false, "use_usg_auth_server": false, "vlan_enabled": false,
	})
}

func radiusProfileTrap() patchedResource {
	return patchedResource{
		typeName: "unifi_radius_profile", collection: "radiusprofile",
		base: radiusProfileBase(), full: radiusProfileFull(),
		change: map[string]any{"name": "staff"}, wire: "name", stored: "edited",
	}
}

func TestRadiusProfileWire(t *testing.T) {
	c := newWireController(t, restCollection("default", "radiusprofile"))
	r := newWireResource(t, c.url, "unifi_radius_profile")
	with := func(extra map[string]any) map[string]any { return merged(radiusProfileFull(), extra) }
	first := radiusProfileServer("10.0.0.5", map[string]any{"port": 1812})
	second := radiusProfileServer("10.0.0.6", map[string]any{"port": 1812})
	changed := radiusProfileServer("10.0.0.6", map[string]any{"port": 11812, "secret": "battery-staple"})
	requireWire(t, "radius_profile", c, r, []wireStep{
		{"create with only the required attributes", radiusProfileBase()},
		{"change one attribute", merged(radiusProfileBase(), map[string]any{"vlan_enabled": true})},
		{"add the server blocks and set every optional attribute", radiusProfileFull()},
		{"add a second authentication server", with(map[string]any{"auth_server": []any{first, second}})},
		{"change a server", with(map[string]any{"auth_server": []any{first, changed}})},
		{"remove the first server", with(map[string]any{"auth_server": []any{changed}})},
		{"change the accounting server", with(map[string]any{
			"auth_server": []any{changed},
			"acct_server": []any{radiusProfileServer("10.0.0.6", map[string]any{"port": 1813})},
		})},
		{"every false and zero interval", merged(radiusProfileZero(), map[string]any{
			"auth_server": []any{changed}, "acct_server": radiusProfileFull()["acct_server"],
		})},
		{"remove every server block", radiusProfileZero()},
	}, "remove every server block") // nothing clears a server list
}

func TestRadiusProfileWireOtherSite(t *testing.T) {
	c := newWireController(t, restCollection("branch", "radiusprofile"))
	r := newWireResource(t, c.url, "unifi_radius_profile")
	full := merged(radiusProfileFull(), map[string]any{"site": "branch"})
	requireWire(t, "radius_profile_full", c, r, []wireStep{
		{"create with every optional attribute and both blocks", full},
		{"change in another site", merged(full, map[string]any{"vlan_wlan_mode": "optional"})},
	})
}

func TestRadiusProfileWireZeroCreate(t *testing.T) {
	c := newWireController(t, restCollection("default", "radiusprofile"))
	r := newWireResource(t, c.url, "unifi_radius_profile")
	requireWire(t, "radius_profile_zero", c, r, []wireStep{
		{"create with every false, zero interval and an empty server secret", merged(radiusProfileZero(), map[string]any{
			"auth_server": []any{radiusProfileServer("10.0.0.5", map[string]any{"secret": ""})},
		})},
	})
}

func TestRadiusProfileTraps(t *testing.T) {
	trap := radiusProfileTrap()
	trap.run(t)

	t.Run("zeros the controller does not report", func(t *testing.T) {
		trap.requireZerosUnreported(t, radiusProfileZero())
	})

	t.Run("a stored server without an address plans nothing", func(t *testing.T) {
		col, _, r := trap.start(t)
		col.docs = []map[string]any{{
			"_id": communityID, "name": "corp",
			"auth_servers": []any{map[string]any{"port": 1812, "x_secret": "correct-horse"}},
		}}
		r.importID(t, communityID)
		r.requireNoChanges(t, merged(trap.base, map[string]any{
			"auth_server": []any{map[string]any{"secret": "correct-horse"}},
		}))
	})

	t.Run("adding a server without an address is refused", func(t *testing.T) {
		_, _, r := trap.start(t)
		plan := r.tryPlan(t, r.config(t, merged(trap.base, map[string]any{
			"auth_server": []any{map[string]any{"secret": "correct-horse"}},
		})))
		if text := protoErrorText(plan.Diagnostics); !strings.Contains(text, "Missing Server Address") {
			t.Errorf("the plan reports %q", text)
		}
	})

	t.Run("an empty server secret plans nothing", func(t *testing.T) {
		trap.requirePlansNothing(t, merged(trap.base, map[string]any{
			"auth_server": []any{radiusProfileServer("10.0.0.5", map[string]any{"secret": ""})},
		}))
	})

	t.Run("a server added without a port is written", func(t *testing.T) {
		col, _, r := trap.start(t)
		r.apply(t, trap.full)
		r.apply(t, merged(trap.full, map[string]any{"auth_server": []any{
			radiusProfileServer("10.0.0.5", map[string]any{"port": 1812}),
			radiusProfileServer("10.0.0.6", nil),
		}}))
		if servers, _ := col.docs[0]["auth_servers"].([]any); len(servers) != 2 {
			t.Errorf("the controller holds %v, want both servers", servers)
		}
	})

	t.Run("withheld server secrets are kept", func(t *testing.T) {
		col, _, r := trap.start(t)
		col.answer = func(doc map[string]any) {
			for _, list := range []string{"auth_servers", "acct_servers"} {
				servers, _ := doc[list].([]any)
				var out []any
				for _, server := range servers {
					held, _ := server.(map[string]any)
					held = merged(held, nil)
					delete(held, "x_secret")
					out = append(out, held)
				}
				if out != nil {
					doc[list] = out
				}
			}
		}
		r.apply(t, trap.full)
		r.requireNoChanges(t, trap.full)
	})

	t.Run("an unmodelled server key survives an update", func(t *testing.T) {
		col, _, r := trap.start(t)
		r.apply(t, trap.full)
		servers, _ := col.docs[0]["auth_servers"].([]any)
		held, _ := servers[0].(map[string]any)
		held["future_key"] = "kept"
		r.apply(t, merged(trap.full, map[string]any{
			"auth_server": []any{radiusProfileServer("10.0.0.5", map[string]any{"port": 1812, "secret": "battery-staple"})},
		}))
		servers, _ = col.docs[0]["auth_servers"].([]any)
		held, _ = servers[0].(map[string]any)
		if held["future_key"] != "kept" {
			t.Errorf("the server is %v after an update, want future_key kept", held)
		}
	})

	t.Run("removed server blocks", func(t *testing.T) {
		trap.requireRemovalHandled(t, trap.full, trap.base)
	})
}

// State from ubiquiti-community/unifi holds "" for a mode nobody set, and the
// controller refuses "" on a write.
func TestRadiusProfileUpdateWithStoredEmptyMode(t *testing.T) {
	for name, doc := range map[string]map[string]any{
		"the controller omits it": {},
		"the controller holds it": {"vlan_wlan_mode": ""},
	} {
		t.Run(name, func(t *testing.T) {
			col := restCollection("default", "radiusprofile")
			col.docs = []map[string]any{merged(doc, map[string]any{"_id": communityID, "name": "corp"})}
			c := newWireController(t, col)
			r := newWireResource(t, c.url, "unifi_radius_profile")
			loadState(t, r, communityInstance{
				SchemaVersion: 2, IdentitySchemaVersion: 2,
				Attributes: json.RawMessage(`{"id":"` + communityID + `","name":"corp","site":"default",` +
					`"vlan":{"enabled":false,"wlan_mode":""}}`),
				Identity: json.RawMessage(`{"id":"` + communityID + `","site":"default"}`),
			})
			r.refresh(t)
			r.apply(t, map[string]any{"name": "staff"})
			writes := c.takeWrites()
			if len(writes) != 1 {
				t.Fatalf("the update sent %v", writes)
			}
			if mode, sent := writes[0].Body["vlan_wlan_mode"]; sent {
				t.Errorf("the update sent vlan_wlan_mode %q", mode)
			}
			r.requireNoChanges(t, map[string]any{"name": "staff"})
		})
	}
}

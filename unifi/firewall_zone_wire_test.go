package unifi

import "testing"

// firewallZoneCollection stores, beside each write, what a controller adds to
// a zone and a key the provider does not model.
func firewallZoneCollection() *wireCollection {
	return &wireCollection{
		path:  "/v2/api/site/default/firewall/zone",
		owned: []string{"cloud_template"},
		store: func(body map[string]any) {
			body["zone_key"] = "internal"
			body["default_zone"] = false
			body["external_id"] = "ext-1"
			body["cloud_template"] = map[string]any{"template_id": "tpl1"}
			body["future_key"] = "kept"
		},
	}
}

func firewallZoneBase() map[string]any { return map[string]any{"name": "lab"} }

func TestFirewallZoneWire(t *testing.T) {
	c := newWireController(t, firewallZoneCollection())
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	with := func(extra map[string]any) map[string]any { return merged(firewallZoneBase(), extra) }
	requireWire(t, "firewall_zone", c, r, []wireStep{
		{"create with only the required attributes", firewallZoneBase()},
		{"change one attribute", with(map[string]any{"name": "lab2"})},
		{"set every optional attribute", with(map[string]any{"network_ids": []any{"net1", "net2"}})},
		{"remove one member", with(map[string]any{"network_ids": []any{"net2"}})},
		{"empty the list", with(map[string]any{"network_ids": []any{}})},
	})
}

func TestFirewallZoneCreateWithNetworksWire(t *testing.T) {
	c := newWireController(t, firewallZoneCollection())
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	requireWire(t, "firewall_zone_create", c, r, []wireStep{
		{"create with every attribute", map[string]any{"name": "lab", "network_ids": []any{"net1"}}},
	})
}

// firewallZoneStored is a controller already holding one zone.
func firewallZoneStored(t *testing.T) (*wireCollection, *wireController) {
	t.Helper()
	col := firewallZoneCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	r.apply(t, map[string]any{"name": "lab", "network_ids": []any{"net1"}})
	return col, c
}

func TestFirewallZoneImportPlansNothing(t *testing.T) {
	for _, handle := range []string{
		"000000000000000000000001", "default:000000000000000000000001", "lab", "name=lab", "default:name=lab",
	} {
		t.Run(handle, func(t *testing.T) {
			_, c := firewallZoneStored(t)
			r := newWireResource(t, c.url, "unifi_firewall_zone")
			r.importID(t, handle)
			r.requireAttr(t, "id", "000000000000000000000001")
			r.requireNoChanges(t, map[string]any{"name": "lab", "network_ids": []any{"net1"}})
		})
	}
}

// network_ids is Optional and Computed, so removing it keeps what is stored.
func TestFirewallZoneRemovedNetworksStay(t *testing.T) {
	col := firewallZoneCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	r.apply(t, map[string]any{"name": "lab", "network_ids": []any{"net1"}})
	r.apply(t, firewallZoneBase())
	r.requireAttr(t, "network_ids", []any{"net1"})
	r.requireNoChanges(t, firewallZoneBase())
}

func TestFirewallZoneDroppedValueIsSeen(t *testing.T) {
	col, c := firewallZoneStored(t)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	r.importID(t, "lab")
	col.store = func(body map[string]any) { body["network_ids"] = []any{"net1"} }
	config := map[string]any{"name": "lab", "network_ids": []any{"net1", "net2"}}
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a network the controller dropped plans nothing")
	}
}

func TestFirewallZoneUnreportedReadOnlyValuesPlanNothing(t *testing.T) {
	col := firewallZoneCollection()
	col.answer = func(doc map[string]any) {
		delete(doc, "zone_key")
		delete(doc, "default_zone")
		delete(doc, "cloud_template")
	}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	config := map[string]any{"name": "lab", "network_ids": []any{"net1"}}
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestFirewallZoneUnmodelledKeySurvives(t *testing.T) {
	col, c := firewallZoneStored(t)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	r.importID(t, "lab")
	// The controller keeps the read-only members a write leaves out.
	col.store = func(body map[string]any) { body["zone_key"] = "internal" }
	col.docs[0]["future_key"] = "mine"
	r.apply(t, map[string]any{"name": "lab2", "network_ids": []any{"net1"}})
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestFirewallZoneDriftIsSeen(t *testing.T) {
	col, c := firewallZoneStored(t)
	r := newWireResource(t, c.url, "unifi_firewall_zone")
	r.importID(t, "lab")
	col.docs[0]["network_ids"] = []any{"net9"}
	if changes := r.changes(t, map[string]any{"name": "lab", "network_ids": []any{"net1"}}); len(changes) == 0 {
		t.Error("a network changed on the controller plans nothing")
	}
}

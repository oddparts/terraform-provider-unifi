package unifi

import "testing"

func natCollection(docs ...map[string]any) *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/nat", docs: docs}
}

func natBase() map[string]any {
	return map[string]any{
		"protocol": "all", "source_filter": map[string]any{}, "destination_filter": map[string]any{},
	}
}

func natFull() map[string]any {
	return map[string]any{
		"type": "DNAT", "description": "web", "enabled": true, "logging": true, "protocol": "tcp",
		"ip_version": "IPV4", "setting_preference": "manual", "rule_index": 7,
		"in_interface": "net1", "out_interface": "net2", "ip_address": "10.0.0.10", "port": "8443",
		"source_filter": map[string]any{
			"filter_type": "ADDRESS_AND_PORT", "address": "198.51.100.0/24", "port": "1024",
			"invert_address": true, "invert_port": true,
			"firewall_group_ids": []any{"fg1"}, "network_conf_id": "net1",
		},
		"destination_filter": map[string]any{
			"filter_type": "FIREWALL_GROUPS", "address": "203.0.113.10", "port": "443",
			"invert_address": true, "invert_port": true,
			"firewall_group_ids": []any{"fg2", "fg3"}, "network_conf_id": "net2",
		},
	}
}

func TestNATWire(t *testing.T) {
	c := newWireController(t, natCollection())
	r := newWireResource(t, c.url, "unifi_nat")
	full := natFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	zeros := with(map[string]any{
		"enabled": false, "logging": false, "description": "", "rule_index": 0,
		"source_filter": map[string]any{
			"filter_type": "NONE", "address": "", "invert_address": false, "invert_port": false,
			"network_conf_id": "",
		},
		"destination_filter": map[string]any{
			"filter_type": "NONE", "address": "", "invert_address": false, "invert_port": false,
			"network_conf_id": "",
		},
	})
	requireWire(t, "nat", c, r, []wireStep{
		{"create with only the required attributes", natBase()},
		{"change one attribute", merged(natBase(), map[string]any{"description": "first"})},
		{"set every optional attribute", full},
		{"false, zero and empty values", zeros},
		{"masquerade sends no address", with(map[string]any{"type": "MASQUERADE"})},
		{"source translation", with(map[string]any{"type": "SNAT"})},
	})
}

func TestNATMasqueradeUpdatesCarryNoAddress(t *testing.T) {
	col, c, r := natStored(t)
	config := merged(natFull(), map[string]any{"type": "MASQUERADE"})
	r.apply(t, config)
	col.docs[0]["ip_address"] = "10.0.0.10" // as an earlier version of this provider left it
	r.apply(t, merged(config, map[string]any{"description": "changed"}))
	for i, write := range c.takeWrites() {
		if address, ok := write.Body["ip_address"]; ok {
			t.Errorf("update %d sent the address %v", i+1, address)
		}
	}
}

// A rule without a rule_index gets the lowest one no other rule holds.
func TestNATAllocatedIndexWire(t *testing.T) {
	c := newWireController(t, natCollection(
		map[string]any{"_id": "aaaaaaaaaaaaaaaaaaaaaaa1", "rule_index": 0},
		map[string]any{"_id": "aaaaaaaaaaaaaaaaaaaaaaa2", "rule_index": 1},
		map[string]any{"_id": "aaaaaaaaaaaaaaaaaaaaaaa3"},
	))
	r := newWireResource(t, c.url, "unifi_nat")
	requireWire(t, "nat_index", c, r, []wireStep{
		{"create without a rule_index", natBase()},
		{"change another attribute", merged(natBase(), map[string]any{"logging": true})},
		{"choose an index", merged(natBase(), map[string]any{"logging": true, "rule_index": 9})},
	})
}

func TestNATMasqueradeCreateWire(t *testing.T) {
	c := newWireController(t, natCollection())
	r := newWireResource(t, c.url, "unifi_nat")
	requireWire(t, "nat_masquerade", c, r, []wireStep{
		{"create a masquerade with empty address and interface", merged(natBase(), map[string]any{
			"type": "MASQUERADE", "ip_address": "", "in_interface": "", "out_interface": "net2",
		})},
	})
}

func natStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := natCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_nat")
	r.apply(t, natFull())
	c.takeWrites()
	return col, c, r
}

// natStoredID is the id of the first rule the fake creates.
const natStoredID = "000000000000000000000001"

func TestNATImportPlansNothing(t *testing.T) {
	_, c, _ := natStored(t)
	r := newWireResource(t, c.url, "unifi_nat")
	r.importID(t, natStoredID)
	r.requireNoChanges(t, natFull())
}

// Removing an Optional attribute that is not Computed.
func TestNATRemovedAttributeIsCleared(t *testing.T) {
	for _, attribute := range []string{"out_interface", "port", "type"} {
		t.Run(attribute, func(t *testing.T) {
			_, _, r := natStored(t)
			config := natFull()
			delete(config, attribute)
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

// An Optional and Computed one keeps what is stored.
func TestNATRemovedDescriptionStays(t *testing.T) {
	_, _, r := natStored(t)
	config := natFull()
	delete(config, "description")
	delete(config, "rule_index")
	r.apply(t, config)
	r.requireAttr(t, "description", "web")
	r.requireAttr(t, "rule_index", 7)
	r.requireNoChanges(t, config)
}

func TestNATDroppedValueIsSeen(t *testing.T) {
	col, _, r := natStored(t)
	col.store = func(body map[string]any) { delete(body, "out_interface") }
	config := merged(natFull(), map[string]any{"out_interface": "net3"})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("an out_interface the controller dropped plans nothing")
	}
}

func TestNATUnreportedValueIsDrift(t *testing.T) {
	col, _, r := natStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "setting_preference") }
	if changes := r.changes(t, natFull()); len(changes) == 0 {
		t.Error("a setting_preference the controller stopped reporting plans nothing")
	}
}

func TestNATUnmodelledKeySurvives(t *testing.T) {
	col, _, r := natStored(t)
	col.docs[0]["future_key"] = "kept"
	r.apply(t, merged(natFull(), map[string]any{"description": "web2"}))
	if got := col.docs[0]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

// A masquerade rule sends no address, whatever is configured.
func TestNATMasqueradeWithAddressPlansNothing(t *testing.T) {
	c := newWireController(t, natCollection())
	r := newWireResource(t, c.url, "unifi_nat")
	for _, address := range []string{"10.0.0.10", "10.0.0.11"} {
		config := merged(natBase(), map[string]any{"type": "MASQUERADE", "ip_address": address})
		r.apply(t, config)
		r.requireNoChanges(t, config)
	}
}

func TestNATEmptiedInterfaceAndAddressAreCleared(t *testing.T) {
	for _, attribute := range []string{"in_interface", "ip_address"} {
		t.Run(attribute, func(t *testing.T) {
			_, _, r := natStored(t)
			config := merged(natFull(), map[string]any{"type": "SNAT", attribute: ""})
			if attribute == "ip_address" {
				config["type"] = "MASQUERADE"
			}
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

func TestNATEmptyFirewallGroupsPlanNothing(t *testing.T) {
	_, _, r := natStored(t)
	config := merged(natFull(), map[string]any{"source_filter": map[string]any{
		"filter_type": "NONE", "firewall_group_ids": []any{},
	}})
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

// iid is a member of a filter the provider does not model.
func TestNATUnmodelledFilterMemberSurvives(t *testing.T) {
	col, _, r := natStored(t)
	col.docs[0]["source_filter"].(map[string]any)["iid"] = "::1" //nolint:forcetypeassert // the fake holds what was sent
	r.apply(t, merged(natFull(), map[string]any{"description": "web2"}))
	if got := col.docs[0]["source_filter"].(map[string]any)["iid"]; got != "::1" { //nolint:forcetypeassert // as above
		t.Errorf("source_filter.iid = %v after an update, want it kept", got)
	}
}

func TestNATDriftIsSeen(t *testing.T) {
	col, _, r := natStored(t)
	col.docs[0]["ip_address"] = "10.0.0.99"
	if changes := r.changes(t, natFull()); len(changes) == 0 {
		t.Error("an address changed on the controller plans nothing")
	}
}

// Losing an index is drift, also when the index was zero.
func TestAnIndexTheControllerLostIsNotZero(t *testing.T) {
	col := natCollection()
	r := newWireResource(t, newWireController(t, col).url, "unifi_nat")
	config := merged(natFull(), map[string]any{"rule_index": 0})
	r.apply(t, config)
	r.requireNoChanges(t, config)
	delete(col.docs[0], "rule_index")
	r.refresh(t)
	r.requireAttr(t, "rule_index", nil)
	if len(r.changes(t, config)) == 0 {
		t.Error("the plan does not put the index back")
	}
}

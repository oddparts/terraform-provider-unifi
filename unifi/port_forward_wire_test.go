package unifi

import "testing"

func portForwardCollection() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/portforward", v1: true}
}

func portForwardFull() map[string]any {
	return map[string]any{
		"name": "web", "enabled": true, "logging": true, "protocol": "tcp",
		"wan":             map[string]any{"interface": "wan", "ip_address": "203.0.113.10", "port": "443"},
		"forward":         map[string]any{"ip": "10.0.0.10", "port": "8443"},
		"source_limiting": map[string]any{"ip": "198.51.100.0/24", "enabled": true, "type": "ip"},
		"destination_ips": []any{map[string]any{"destination_ip": "203.0.113.11", "interface": "wan"}},
	}
}

// A create names a boolean the configuration leaves out as false, not at all
// or as null.
func TestCreateSendsFalseForAnUnsetBool(t *testing.T) {
	c := newWireController(t, portForwardCollection())
	r := newWireResource(t, c.url, "unifi_port_forward")
	r.apply(t, map[string]any{"name": "web"})
	if got := c.takeWrites()[0].Body["src_limiting_enabled"]; got != false {
		t.Errorf("src_limiting_enabled = %v on a create, want false", got)
	}
}

func TestPortForwardWire(t *testing.T) {
	c := newWireController(t, portForwardCollection())
	r := newWireResource(t, c.url, "unifi_port_forward")
	full := portForwardFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	zeros := with(map[string]any{
		"enabled": false, "logging": false,
		"source_limiting": map[string]any{"ip": "198.51.100.0/24", "enabled": false, "type": "ip"},
	})
	requireWire(t, "port_forward", c, r, []wireStep{
		{"create with nothing configured", map[string]any{}},
		{"change one attribute", map[string]any{"name": "web"}},
		{"set every optional attribute", full},
		{"false values", zeros},
		{"change a member of each block", merged(zeros, map[string]any{
			"wan":     map[string]any{"interface": "wan2", "ip_address": "203.0.113.10", "port": "444"},
			"forward": map[string]any{"ip": "10.0.0.11", "port": "8443"},
		})},
		{"add and change destination addresses", with(map[string]any{"destination_ips": []any{
			map[string]any{"destination_ip": "203.0.113.12", "interface": "wan"},
			map[string]any{"destination_ip": "203.0.113.13", "interface": "wan2"},
		}})},
		{"remove a destination address", with(map[string]any{"destination_ips": []any{
			map[string]any{"destination_ip": "203.0.113.13", "interface": "wan2"},
		}})},
		{"limit by firewall group", with(map[string]any{
			"source_limiting": map[string]any{"firewall_group_id": "fg1", "enabled": true, "type": "firewall_group"},
		})},
	})
}

// A block with some members set writes those wires alone, and the type of
// source limiting is inferred from what names the source.
func TestPortForwardPartialBlocksWire(t *testing.T) {
	c := newWireController(t, portForwardCollection())
	r := newWireResource(t, c.url, "unifi_port_forward")
	ip := map[string]any{
		"wan": map[string]any{"port": "443"}, "forward": map[string]any{"ip": "10.0.0.10"},
		"source_limiting": map[string]any{"ip": "198.51.100.7"},
	}
	requireWire(t, "port_forward_partial", c, r, []wireStep{
		{"create with partial blocks", ip},
		{"add the remaining wan and forward members", merged(ip, map[string]any{
			"wan":     map[string]any{"interface": "both", "port": "443"},
			"forward": map[string]any{"ip": "10.0.0.10", "port": "8443"},
		})},
	})
}

func TestPortForwardFirewallGroupInferredWire(t *testing.T) {
	c := newWireController(t, portForwardCollection())
	r := newWireResource(t, c.url, "unifi_port_forward")
	requireWire(t, "port_forward_group", c, r, []wireStep{
		{"create with only a source firewall group", map[string]any{
			"source_limiting": map[string]any{"firewall_group_id": "fg1"},
			"destination_ips": []any{map[string]any{"interface": "wan"}},
		}},
	})
}

const portForwardID = "000000000000000000000001"

func portForwardStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := portForwardCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_port_forward")
	r.apply(t, portForwardFull())
	c.takeWrites()
	return col, c, r
}

func TestPortForwardImportPlansNothing(t *testing.T) {
	_, c, _ := portForwardStored(t)
	r := newWireResource(t, c.url, "unifi_port_forward")
	r.importID(t, portForwardID)
	r.requireNoChanges(t, portForwardFull())
}

// src "any" with limiting disabled is what the controller reports of an
// unrestricted rule, not a source_limiting block.
func TestPortForwardDefaultSourceReadsAsNoBlock(t *testing.T) {
	col := portForwardCollection()
	col.store = func(body map[string]any) { body["src"] = "any"; body["src_limiting_enabled"] = false }
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_port_forward")
	config := map[string]any{"name": "web"}
	r.apply(t, config)
	r.requireAttr(t, "source_limiting", nil)
	r.requireNoChanges(t, config)
}

// The controller refuses an empty value for these and keeps an omitted one.
func TestPortForwardRemovalThatCannotBeWrittenIsReported(t *testing.T) {
	fixture := wireFixture{
		"unifi_port_forward", func() []*wireCollection { return []*wireCollection{portForwardCollection()} }, portForwardFull(),
	}
	for _, attribute := range []string{"wan", "forward", "name"} {
		t.Run(attribute, func(t *testing.T) { fixture.requireRemovalReported(t, attribute) })
	}
}

func TestPortForwardRemovedSourceLimitingIsLifted(t *testing.T) {
	for name, limit := range map[string]map[string]any{
		"address":        {"ip": "198.51.100.0/24", "enabled": true, "type": "ip"},
		"firewall group": {"firewall_group_id": "fg1", "enabled": true, "type": "firewall_group"},
	} {
		t.Run(name, func(t *testing.T) {
			col, _, r := portForwardStored(t)
			r.apply(t, merged(portForwardFull(), map[string]any{"source_limiting": limit}))
			config := merged(portForwardFull(), map[string]any{"source_limiting": nil})
			r.apply(t, config)
			if doc := col.docs[0]; doc["src"] != "any" || doc["src_limiting_enabled"] != false {
				t.Errorf("the controller still limits to %v (enabled %v)", doc["src"], doc["src_limiting_enabled"])
			}
			r.requireNoChanges(t, config)
			col.docs[0]["src_limiting_enabled"] = true
			if len(r.changes(t, config)) == 0 {
				t.Error("source limiting turned on again plans nothing")
			}
		})
	}
}

func TestPortForwardRemovedDestinationListIsCleared(t *testing.T) {
	col, _, r := portForwardStored(t)
	config := portForwardFull()
	delete(config, "destination_ips")
	r.apply(t, config)
	if got, ok := col.docs[0]["destination_ips"].([]any); !ok || len(got) > 0 {
		t.Errorf("destination_ips = %v after removing it, want []", col.docs[0]["destination_ips"])
	}
	r.requireNoChanges(t, config)
}

// Going back from a firewall group to an address leaves the group out of the
// configuration, which a merging write does not take back.
func TestPortForwardGroupToAddress(t *testing.T) {
	_, _, r := portForwardStored(t)
	r.apply(t, merged(portForwardFull(), map[string]any{"source_limiting": map[string]any{"firewall_group_id": "fg1"}}))
	r.apply(t, portForwardFull())
	r.requireNoChanges(t, portForwardFull())
}

func TestPortForwardRemovedAddressIsLifted(t *testing.T) {
	col, _, r := portForwardStored(t)
	config := merged(portForwardFull(), map[string]any{"wan": map[string]any{"interface": "wan", "port": "443"}})
	r.apply(t, config)
	if got := col.docs[0]["destination_ip"]; got != "any" {
		t.Errorf("destination_ip = %v after removing it, want any", got)
	}
	r.requireNoChanges(t, config)
	r.apply(t, merged(config, map[string]any{"wan": map[string]any{"interface": "wan", "port": "443", "ip_address": "any"}}))
}

func TestPortForwardEmptyDestinationListPlansNothing(t *testing.T) {
	_, _, r := portForwardStored(t)
	config := merged(portForwardFull(), map[string]any{"destination_ips": []any{}})
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestPortForwardDroppedValueIsSeen(t *testing.T) {
	col, _, r := portForwardStored(t)
	col.store = func(body map[string]any) { delete(body, "fwd") }
	config := merged(portForwardFull(), map[string]any{"forward": map[string]any{"ip": "10.0.0.99", "port": "8443"}})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a forward address the controller dropped plans nothing")
	}
}

func TestPortForwardUnreportedValueIsDrift(t *testing.T) {
	col, _, r := portForwardStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "destination_ips") }
	if changes := r.changes(t, portForwardFull()); len(changes) == 0 {
		t.Error("destination addresses the controller stopped reporting plan nothing")
	}
}

func TestPortForwardUnmodelledKeySurvives(t *testing.T) {
	col, _, r := portForwardStored(t)
	col.docs[0]["future_key"] = "kept"
	r.apply(t, merged(portForwardFull(), map[string]any{"name": "web2"}))
	if got := col.docs[0]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestPortForwardDriftIsSeen(t *testing.T) {
	col, _, r := portForwardStored(t)
	col.docs[0]["dst_port"] = "8080"
	if changes := r.changes(t, portForwardFull()); len(changes) == 0 {
		t.Error("a port changed on the controller plans nothing")
	}
}

package unifi

import (
	"fmt"
	"maps"
	"testing"
)

// ospfRouterStore keeps what a controller holds beyond the configuration: a key
// set in its UI on the net1 and net2 interfaces, and a key the provider does not model.
func ospfRouterStore(body map[string]any) {
	body["device_mac"] = "aa:bb:cc:00:00:01"
	body["future_key"] = "kept"
	interfaces, ok := body["interfaces"].([]any)
	if !ok {
		return
	}
	held := make([]any, len(interfaces))
	for i, element := range interfaces {
		object := maps.Clone(element.(map[string]any)) //nolint:forcetypeassert // a write of another shape should fail loudly
		switch object["network_id"] {
		case "net1":
			object["plain_text_authentication_key"] = "net1-plain"
		case "net2":
			object["md5_authentication_keys"] = []any{map[string]any{"id": 1, "key": "net2-md5"}}
		}
		held[i] = object
	}
	body["interfaces"] = held
}

func ospfRouterCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/ospf/router", store: ospfRouterStore}
}

func ospfRouterBase() map[string]any {
	return map[string]any{
		"router_id": "10.0.0.1",
		"areas":     []any{map[string]any{"network_ids": []any{"net1"}}},
	}
}

func TestOSPFRouterWire(t *testing.T) {
	c := newWireController(t, ospfRouterCollection())
	r := newWireResource(t, c.url, "unifi_ospf_router")
	with := func(extra map[string]any) map[string]any { return merged(ospfRouterBase(), extra) }
	full := map[string]any{
		"announce_default_route": true, "enabled": true,
		"redistribute_bgp_routes": true, "redistribute_bgp_routes_metric_type": "e1",
		"redistribute_connected_routes": true, "redistribute_connected_routes_metric_type": "e2",
		"redistribute_static_routes": true, "redistribute_static_routes_metric_type": "e1",
		"areas": []any{
			map[string]any{"area_id": "0.0.0.0", "area_type": "normal", "name": "backbone", "network_ids": []any{"net1"}},
			map[string]any{"area_id": "0.0.0.1", "area_type": "stub", "name": "edge", "network_ids": []any{"net2", "net3"}},
		},
	}
	zeros := merged(full, map[string]any{
		"announce_default_route": false, "enabled": false, "redistribute_bgp_routes": false,
		"redistribute_connected_routes": false, "redistribute_static_routes": false,
	})
	requireWire(t, "ospf_router", c, r, []wireStep{
		{"create with only the required attributes", ospfRouterBase()},
		{"change one attribute", with(map[string]any{"router_id": "10.0.0.2"})},
		{"set every optional attribute", with(full)},
		{"false values", with(zeros)},
		{"remove an area and its optional members", with(merged(zeros, map[string]any{
			"areas": []any{map[string]any{"area_type": "nssa", "network_ids": []any{"net2"}}},
		}))},
	})
}

func TestOSPFRouterInterfacesWire(t *testing.T) {
	c := newWireController(t, ospfRouterCollection())
	r := newWireResource(t, c.url, "unifi_ospf_router")
	with := func(interfaces ...any) map[string]any {
		return merged(ospfRouterBase(), map[string]any{"interfaces": append([]any{}, interfaces...)})
	}
	first := map[string]any{
		"network_id": "net1", "authentication_type": "plain_text", "cost": 10, "dead_interval": 40,
		"hello_interval": 10, "priority": 1, "passive_interface": true,
	}
	second := map[string]any{"network_id": "net2", "authentication_type": "md5"}
	zero := map[string]any{
		"network_id": "net1", "cost": 0, "dead_interval": 0, "hello_interval": 0, "priority": 0,
		"passive_interface": false,
	}
	requireWire(t, "ospf_router_interfaces", c, r, []wireStep{
		{"create with two interfaces", with(first, second)},
		{"change an interface member", with(merged(first, map[string]any{"cost": 20}), second)},
		{"zero values", with(zero, second)},
		{"change an unrelated attribute", merged(with(zero, second), map[string]any{"enabled": false})},
	})
}

func TestOSPFRouterAuthenticationTypes(t *testing.T) {
	r := newWireResource(t, newWireController(t, ospfRouterCollection()).url, "unifi_ospf_router")
	for value, valid := range map[string]bool{"off": true, "plain_text": true, "md5": true, "plain": false, "": false} {
		config := merged(ospfRouterBase(), map[string]any{
			"interfaces": []any{map[string]any{"network_id": "net1", "authentication_type": value}},
		})
		if found := validationErrors(t, r, config); (len(found) == 0) != valid {
			t.Errorf("%q: errors at %q, want it valid: %t", value, found, valid)
		}
	}
}

func ospfRouterConfig() map[string]any {
	return merged(ospfRouterBase(), map[string]any{"interfaces": []any{
		map[string]any{"network_id": "net1"}, map[string]any{"network_id": "net2"},
	}})
}

func ospfRouterStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := ospfRouterCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_ospf_router")
	r.apply(t, ospfRouterConfig())
	c.takeWrites()
	return col, c, r
}

func ospfRouterRequireKeys(t *testing.T, col *wireCollection) {
	t.Helper()
	interfaces := col.docs[0]["interfaces"].([]any) //nolint:forcetypeassert // the fake holds what was sent
	for _, element := range interfaces {
		object := element.(map[string]any) //nolint:forcetypeassert // the fake holds what was sent
		switch object["network_id"] {
		case "net1":
			if object["plain_text_authentication_key"] != "net1-plain" {
				t.Errorf("the net1 key is %v", object["plain_text_authentication_key"])
			}
		case "net2":
			if object["md5_authentication_keys"] == nil {
				t.Error("the net2 keys are gone")
			}
		}
	}
}

func TestOSPFRouterImportPlansNothing(t *testing.T) {
	col, c, _ := ospfRouterStored(t)
	r := newWireResource(t, c.url, "unifi_ospf_router")
	r.importID(t, "000000000000000000000001")
	r.requireNoChanges(t, ospfRouterConfig())
	// The keys reach the write that follows an import.
	col.store = nil
	r.apply(t, merged(ospfRouterConfig(), map[string]any{"router_id": "10.0.0.9"}))
	ospfRouterRequireKeys(t, col)
}

// ospfRouterInterface is the stored interface at a position, to edit.
func ospfRouterInterface(col *wireCollection, at int) map[string]any {
	return col.docs[0]["interfaces"].([]any)[at].(map[string]any) //nolint:forcetypeassert // the fake holds what was sent
}

func ospfRouterNewCost() map[string]any {
	return merged(ospfRouterBase(), map[string]any{"interfaces": []any{
		map[string]any{"network_id": "net1", "cost": 20}, map[string]any{"network_id": "net2"},
	}})
}

func TestOSPFRouterRemovedKeysStayRemoved(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = nil
	delete(ospfRouterInterface(col, 0), "plain_text_authentication_key")
	delete(ospfRouterInterface(col, 1), "md5_authentication_keys")
	r.requireNoChanges(t, ospfRouterConfig())
	r.apply(t, ospfRouterNewCost())
	if got := ospfRouterInterface(col, 0)["plain_text_authentication_key"]; got != nil {
		t.Errorf("the update brought back the key %v", got)
	}
	if got := ospfRouterInterface(col, 1)["md5_authentication_keys"]; got != nil {
		t.Errorf("the update brought back the keys %v", got)
	}
	r.requireNoChanges(t, ospfRouterNewCost())
}

func TestOSPFRouterRefusesToStoreAMask(t *testing.T) {
	for name, hide := range map[string]func(*wireCollection){
		"plain text": func(col *wireCollection) { ospfRouterInterface(col, 0)["plain_text_authentication_key"] = "****" },
		"MD5": func(col *wireCollection) {
			ospfRouterInterface(col, 1)["md5_authentication_keys"] = []any{map[string]any{"id": 1, "key": "****"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			col, c, r := ospfRouterStored(t)
			hide(col)
			diags, _ := r.tryApply(t, r.config(t, ospfRouterNewCost()))
			requireDiagnostic(t, diags, "shows only a mask in place of a secret")
			requireNoWrites(t, c)
		})
	}
}

// A key rotated on the controller after the plan was made is the one it keeps.
func TestOSPFRouterRotatedKeysSurvive(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = nil
	ospfRouterInterface(col, 0)["plain_text_authentication_key"] = "net1-rotated"
	rotated := []any{map[string]any{"id": 1, "key": "net2-rotated"}, map[string]any{"id": 2, "key": "net2-second"}}
	ospfRouterInterface(col, 1)["md5_authentication_keys"] = rotated

	r.apply(t, ospfRouterNewCost())
	if got := ospfRouterInterface(col, 0)["plain_text_authentication_key"]; got != "net1-rotated" {
		t.Errorf("the net1 key is %v after the update", got)
	}
	if got, want := fmt.Sprint(ospfRouterInterface(col, 1)["md5_authentication_keys"]), fmt.Sprint(rotated); got != want {
		t.Errorf("the net2 keys are %s after the update, want %s", got, want)
	}
	r.requireNoChanges(t, ospfRouterNewCost())
}

func TestOSPFRouterRemovedInterfacesAreCleared(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	r.apply(t, ospfRouterBase())
	if got, ok := col.docs[0]["interfaces"]; ok {
		t.Errorf("the controller still stores interfaces = %v", got)
	}
	r.requireNoChanges(t, ospfRouterBase())
}

func TestOSPFRouterRemovedMetricTypeIsCleared(t *testing.T) {
	col := ospfRouterCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_ospf_router")
	r.apply(t, merged(ospfRouterBase(), map[string]any{"redistribute_static_routes_metric_type": "e1"}))
	r.apply(t, ospfRouterBase())
	r.requireNoChanges(t, ospfRouterBase())
}

func TestOSPFRouterAddedInterfaceIsSent(t *testing.T) {
	for name, before := range map[string]map[string]any{
		"to none": ospfRouterBase(), "to two": ospfRouterConfig(),
	} {
		t.Run(name, func(t *testing.T) {
			col := ospfRouterCollection()
			c := newWireController(t, col)
			r := newWireResource(t, c.url, "unifi_ospf_router")
			r.apply(t, before)
			held, _ := before["interfaces"].([]any)
			config := merged(before, map[string]any{"interfaces": append(append([]any{}, held...), map[string]any{"network_id": "net3"})})
			r.apply(t, config)
			if sent, _ := col.docs[0]["interfaces"].([]any); len(sent) != len(held)+1 {
				t.Errorf("the controller holds %d interfaces, want %d", len(sent), len(held)+1)
			}
			r.requireNoChanges(t, config)
		})
	}
}

func TestOSPFRouterEmptyInterfacesPlanNothing(t *testing.T) {
	_, _, r := ospfRouterStored(t)
	config := merged(ospfRouterBase(), map[string]any{"interfaces": []any{}})
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

// An interface moved to another network leaves the old one's keys behind.
func TestOSPFRouterRepointedInterfaceTakesNoKeys(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = nil
	r.apply(t, merged(ospfRouterBase(), map[string]any{"interfaces": []any{
		map[string]any{"network_id": "net1"}, map[string]any{"network_id": "net3"},
	}}))
	second := col.docs[0]["interfaces"].([]any)[1].(map[string]any) //nolint:forcetypeassert // the fake holds what was sent
	if keys := second["md5_authentication_keys"]; keys != nil {
		t.Errorf("net3 was sent %v", keys)
	}
}

// Keys are documented as following their network when the list is reordered.
func TestOSPFRouterReorderedInterfacesKeepTheirKeys(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = nil
	r.apply(t, merged(ospfRouterBase(), map[string]any{"interfaces": []any{
		map[string]any{"network_id": "net2"}, map[string]any{"network_id": "net1"},
	}}))
	ospfRouterRequireKeys(t, col)
	for _, element := range col.docs[0]["interfaces"].([]any) { //nolint:forcetypeassert // the fake holds what was sent
		object := element.(map[string]any) //nolint:forcetypeassert // the fake holds what was sent
		if object["network_id"] == "net2" && object["plain_text_authentication_key"] != nil {
			t.Errorf("net2 was sent net1's key")
		}
	}
}

func TestOSPFRouterDroppedValueIsSeen(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = func(body map[string]any) { body["announce_default_route"] = false }
	config := merged(ospfRouterConfig(), map[string]any{"announce_default_route": true})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("an announce_default_route the controller dropped plans nothing")
	}
}

func TestOSPFRouterUnmodelledKeySurvives(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, merged(ospfRouterConfig(), map[string]any{"router_id": "10.0.0.9"}))
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestOSPFRouterDriftIsSeen(t *testing.T) {
	col, _, r := ospfRouterStored(t)
	col.docs[0]["router_id"] = "10.0.0.99"
	if changes := r.changes(t, ospfRouterConfig()); len(changes) == 0 {
		t.Error("a router id changed on the controller plans nothing")
	}
}

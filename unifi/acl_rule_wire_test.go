package unifi

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ui "oddparts.dev/go-unifi/unifi"
)

func aclRuleCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/acl-rules"}
}

func aclRuleBase() map[string]any {
	return map[string]any{
		"name": "no cameras to servers", "type": "IPV4", "action": "BLOCK",
		"source":      map[string]any{"type": "NETWORK", "network_ids": []any{"net1"}},
		"destination": map[string]any{"type": "IP_OR_SUBNET", "ips": []any{"192.0.2.0/24"}},
	}
}

func aclRuleFull() map[string]any {
	return map[string]any{
		"name": "no cameras to servers", "type": "IPV4", "action": "ALLOW", "enabled": false,
		"description": "Cameras only answer the recorder", "rule_index": 5, "protocol": "TCP_AND_UDP",
		"specific_enforcers": []any{"00:00:5e:00:53:01", "00:00:5e:00:53:02"},
		"source":             map[string]any{"type": "NETWORK", "network_ids": []any{"net1", "net2"}, "ports": []any{1024}},
		"destination":        map[string]any{"type": "IP_OR_SUBNET", "ips": []any{"192.0.2.0/24"}, "ports": []any{80, 443}},
	}
}

func aclRuleMAC() map[string]any {
	return map[string]any{
		"name": "one camera", "type": "MAC", "action": "BLOCK", "network_id": "net1",
		"source": map[string]any{
			"type": "CLIENT_MAC", "client_macs": []any{"00:00:5e:00:53:03"}, "mac_mask": "ff:ff:ff:00:00:00",
		},
		"destination": map[string]any{"type": "CLIENT_MAC", "client_macs": []any{"00:00:5e:00:53:04"}},
	}
}

func TestAclRuleWire(t *testing.T) {
	c := newWireController(t, aclRuleCollection())
	r := newWireResource(t, c.url, "unifi_acl_rule")
	with := func(extra map[string]any) map[string]any { return merged(aclRuleBase(), extra) }
	requireWire(t, "acl_rule", c, r, []wireStep{
		{"create with only the required attributes", aclRuleBase()},
		{"change one attribute", with(map[string]any{"action": "ALLOW"})},
		{"set every optional attribute", aclRuleFull()},
		{"remove every optional attribute", aclRuleBase()},
		{"zero, false and empty values", with(map[string]any{
			"enabled": false, "rule_index": 0, "protocol": "ALL", "description": "",
			"source": map[string]any{"type": "NETWORK", "network_ids": []any{}},
		})},
		{"match hardware addresses", aclRuleMAC()},
		{"match IPv6", with(map[string]any{
			"type": "IPV6", "action": "ALLOW",
			"destination": map[string]any{"type": "IP_OR_SUBNET", "ips": []any{"2001:db8::/64"}},
		})},
		{"match IPv4 again", aclRuleBase()},
	})
}

// The controller refuses an enabled rule without the list its type names, so
// an empty one, which matches anything, is sent on create.
func TestAclRuleMatchingAnythingWire(t *testing.T) {
	c := newWireController(t, aclRuleCollection())
	r := newWireResource(t, c.url, "unifi_acl_rule")
	requireWire(t, "acl_rule_any", c, r, []wireStep{
		{"create with a destination that matches any network", merged(aclRuleBase(), map[string]any{
			"destination": map[string]any{"type": "NETWORK", "network_ids": []any{}},
		})},
		{"name the network", merged(aclRuleBase(), map[string]any{
			"destination": map[string]any{"type": "NETWORK", "network_ids": []any{"net2"}},
		})},
	})
}

// A removed attribute leaves the stored rule.
func TestAclRuleRemovedAttributeIsCleared(t *testing.T) {
	col := aclRuleCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.apply(t, aclRuleFull())
	r.apply(t, aclRuleBase())
	stored := col.docs[0]
	if got, ok := stored["description"]; ok {
		t.Errorf("the controller still stores description = %v", got)
	}
	if got := stored["ip_acl_protocol"]; got != "ALL" {
		t.Errorf("ip_acl_protocol = %v after its removal, want ALL", got)
	}
	// The controller refuses a rule without the key.
	if got, ok := stored["specific_enforcers"].([]any); !ok || len(got) != 0 {
		t.Errorf("specific_enforcers = %v after its removal, want an empty list", stored["specific_enforcers"])
	}
	for _, side := range []string{"traffic_source", "traffic_destination"} {
		members, _ := stored[side].(map[string]any)
		if got, ok := members["ports"]; ok {
			t.Errorf("the controller still stores %s.ports = %v", side, got)
		}
	}
	r.requireNoChanges(t, aclRuleBase())

	r.apply(t, aclRuleMAC())
	if got, ok := col.docs[0]["ip_acl_protocol"]; ok {
		t.Errorf("a MAC rule still stores ip_acl_protocol = %v", got)
	}
}

// aclRuleStored is a rule as the controller answers it.
func aclRuleStored() map[string]any {
	return map[string]any{
		"_id": "000000000000000000000001", "name": "no cameras to servers", "enabled": true, "type": "IPV4",
		"action": "BLOCK", "acl_index": 3, "ip_acl_protocol": "ALL", "predefined": false, "specific_enforcers": []any{},
		"traffic_source":      map[string]any{"type": "NETWORK", "network_ids": []any{"net1"}, "ports": []any{}},
		"traffic_destination": map[string]any{"type": "IP_OR_SUBNET", "ips_or_subnets": []any{"192.0.2.0/24"}, "ports": []any{}},
	}
}

func TestAclRuleImportPlansNothing(t *testing.T) {
	col := aclRuleCollection()
	col.docs = []map[string]any{aclRuleStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.importID(t, "000000000000000000000001")
	r.requireAttr(t, "rule_index", 3)
	r.requireNoChanges(t, aclRuleBase())
}

// An empty list, which matches anything, survives an import and an update.
func TestAclRuleMatchingAnythingIsKept(t *testing.T) {
	col := aclRuleCollection()
	stored := aclRuleStored()
	stored["traffic_source"] = map[string]any{"type": "NETWORK", "network_ids": []any{}}
	col.docs = []map[string]any{stored}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.importID(t, "000000000000000000000001")
	anything := merged(aclRuleBase(), map[string]any{"source": map[string]any{"type": "NETWORK", "network_ids": []any{}}})
	r.requireNoChanges(t, anything)
	r.apply(t, merged(anything, map[string]any{"action": "ALLOW"}))
	source, _ := col.docs[0]["traffic_source"].(map[string]any)
	if got, ok := source["network_ids"].([]any); !ok || len(got) != 0 {
		t.Errorf("network_ids = %v after an update, want an empty list", source["network_ids"])
	}
}

// Keys this provider does not model survive an update, nested ones included.
func TestAclRuleUnmodelledKeysSurvive(t *testing.T) {
	col := aclRuleCollection()
	stored := aclRuleStored()
	stored["future_key"] = "kept"
	stored["traffic_source"] = map[string]any{"type": "NETWORK", "network_ids": []any{"net1"}, "future_key": "kept"}
	col.docs = []map[string]any{stored}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.importID(t, "000000000000000000000001")
	r.apply(t, merged(aclRuleBase(), map[string]any{
		"source": map[string]any{"type": "NETWORK", "network_ids": []any{"net2"}},
	}))
	source, _ := col.docs[0]["traffic_source"].(map[string]any)
	if col.docs[0]["future_key"] != "kept" || source["future_key"] != "kept" {
		t.Errorf("an update dropped future_key: %v", col.docs[0])
	}
}

// Drift made on the controller reaches the plan.
func TestAclRuleDriftIsSeen(t *testing.T) {
	col := aclRuleCollection()
	col.docs = []map[string]any{aclRuleStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.importID(t, "000000000000000000000001")
	config := merged(aclRuleBase(), map[string]any{"rule_index": 3})
	for wire, value := range map[string]any{
		"acl_index": 4, "ip_acl_protocol": "TCP", "specific_enforcers": []any{"00:00:5e:00:53:01"},
		"traffic_source": map[string]any{"type": "NETWORK", "network_ids": []any{}},
	} {
		col.docs[0] = merged(aclRuleStored(), map[string]any{wire: value})
		if changes := r.changes(t, config); len(changes) == 0 {
			t.Errorf("%s changed on the controller and the plan is empty", wire)
		}
	}
}

// A value the controller drops is reported by name.
func TestAclRuleDroppedValueIsReported(t *testing.T) {
	col := aclRuleCollection()
	col.store = func(body map[string]any) { delete(body, "description") }
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_acl_rule")
	r.apply(t, aclRuleBase())
	diags, _ := r.tryApply(t, r.config(t, merged(aclRuleBase(), map[string]any{"description": "x"})))
	if len(diags) != 1 || !strings.Contains(diags[0].Detail, "description") {
		t.Errorf("diagnostics = %v, want one naming description", diags)
	}
}

func TestAclRuleConfigIsValidated(t *testing.T) {
	c := newWireController(t, aclRuleCollection())
	r := newWireResource(t, c.url, "unifi_acl_rule")
	source := func(extra map[string]any) map[string]any { return map[string]any{"source": extra} }
	macs := map[string]any{"type": "CLIENT_MAC", "client_macs": []any{"00:00:5e:00:53:01"}}
	ports := map[string]any{"type": "NETWORK", "network_ids": []any{"net1"}, "ports": []any{443}}
	requireRefusedConfigs(t, r, aclRuleBase(), map[string]map[string]any{
		"clients in an IPv4 rule":    source(macs),
		"networks in a MAC rule":     {"type": "MAC", "network_id": "net1"},
		"ports without a protocol":   source(ports),
		"ports on every protocol":    merged(source(ports), map[string]any{"protocol": "ALL"}),
		"ports in an IPv6 rule":      merged(source(ports), map[string]any{"type": "IPV6", "protocol": "TCP"}),
		"networks without a list":    source(map[string]any{"type": "NETWORK"}),
		"addresses on a network":     source(map[string]any{"type": "NETWORK", "network_ids": []any{"net1"}, "ips": []any{"192.0.2.1"}}),
		"a MAC rule with no network": merged(aclRuleMAC(), map[string]any{"network_id": nil}),
		"a MAC rule with ports": merged(aclRuleMAC(), map[string]any{
			"protocol": "TCP", "source": merged(macs, map[string]any{"ports": []any{443}}),
		}),
	})
	accepted := map[string]map[string]any{
		"base": aclRuleBase(), "full": aclRuleFull(), "mac": aclRuleMAC(),
		"a disabled MAC rule with no network": merged(aclRuleMAC(), map[string]any{"network_id": nil, "enabled": false}),
		"any network":                         merged(aclRuleBase(), source(map[string]any{"type": "NETWORK", "network_ids": []any{}})),
	}
	for _, name := range slices.Sorted(maps.Keys(accepted)) {
		if problems := configErrors(t, r, accepted[name]); len(problems) > 0 {
			t.Errorf("%s is refused: %v", name, problems)
		}
	}
}

// Rules created in parallel without an index each land after the last one.
func TestAclRuleParallelCreatesDoNotCollide(t *testing.T) {
	var mu sync.Mutex
	stored := []ui.ACLRule{{ACLIndex: new(int64(7))}, {ACLIndex: new(int64(2))}}
	create := aclRuleAllocatingCreate(
		func(_ context.Context, _ string, in *ui.ACLRule) (*ui.ACLRule, error) {
			time.Sleep(time.Millisecond)
			mu.Lock()
			defer mu.Unlock()
			stored = append(stored, *in)
			return in, nil
		},
		func(context.Context, string) ([]ui.ACLRule, error) {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(stored), nil
		}, &siteLocks{})

	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if _, err := create(t.Context(), "default", &ui.ACLRule{Name: new(fmt.Sprint(i))}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var got []int64
	for _, rule := range stored[2:] {
		got = append(got, *rule.ACLIndex)
	}
	if want := []int64{8, 9, 10, 11, 12, 13, 14, 15, 16, 17}; !slices.Equal(got, want) {
		t.Errorf("indexes = %v, want %v", got, want)
	}
}

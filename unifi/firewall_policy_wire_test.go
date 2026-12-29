package unifi

import (
	"maps"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func firewallPolicyCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/firewall-policies"}
}

func firewallPolicyEndpoint(zone string, extra map[string]any) map[string]any {
	return merged(map[string]any{"zone_id": zone, "matching_target": "ANY"}, extra)
}

func firewallPolicyBase() map[string]any {
	return map[string]any{
		"action": "ALLOW", "name": "lan to dmz",
		"source":      firewallPolicyEndpoint("zone1", nil),
		"destination": firewallPolicyEndpoint("zone2", nil),
	}
}

func firewallPolicyFull() map[string]any {
	return map[string]any{
		"action": "BLOCK", "name": "lan to dmz", "description": "web only", "enabled": true,
		"ip_version": "IPV4", "logging": true, "protocol": "tcp", "create_allow_respond": false,
		"connection_state_type": "CUSTOM", "connection_states": []any{"NEW", "INVALID"},
		"match_ip_sec_type": "MATCH_NON_IP_SEC",
		"schedule": map[string]any{
			"mode": "CUSTOM", "date": "2030-01-01", "date_start": "2030-01-01", "date_end": "2030-02-01",
			"repeat_on_days": []any{"mon", "fri"}, "time_all_day": false,
			"time_range_start": "09:00", "time_range_end": "17:00",
		},
		"source": map[string]any{
			"zone_id": "zone1", "matching_target": "IP", "ips": []any{"10.0.0.10", "10.0.1.0/24"},
			"port": "1024-2048", "port_matching_type": "SPECIFIC",
			"match_opposite_ips": true, "match_opposite_networks": false, "match_opposite_ports": true,
			"match_mac": false,
		},
		"destination": map[string]any{
			"zone_id": "zone2", "matching_target": "WEB", "web_domains": []any{"example.com", "example.net"},
			"web_matching_type": "ALL", "port": "80,443", "port_matching_type": "SPECIFIC",
			"match_opposite_ips": false, "match_opposite_ports": false,
		},
	}
}

func TestFirewallPolicyWire(t *testing.T) {
	c := newWireController(t, firewallPolicyCollection())
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	full := firewallPolicyFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	source := func(extra map[string]any) map[string]any {
		return with(map[string]any{"source": firewallPolicyEndpoint("zone1", extra)})
	}
	destination := func(extra map[string]any) map[string]any {
		return with(map[string]any{"destination": firewallPolicyEndpoint("zone2", extra)})
	}
	requireWire(t, "firewall_policy", c, r, []wireStep{
		{"create with only the required attributes", firewallPolicyBase()},
		{"change one attribute", merged(firewallPolicyBase(), map[string]any{"action": "REJECT"})},
		{"set every optional attribute", full},
		{"false and empty values", with(map[string]any{
			"enabled": false, "logging": false, "description": "", "connection_state_type": "ALL",
			"connection_states": []any{}, "protocol": "all",
			"schedule": map[string]any{
				"mode": "ALWAYS", "date": "", "date_start": "", "date_end": "",
				"time_all_day": false, "time_range_start": "", "time_range_end": "",
			},
		})},
		{"allow with a respond rule", with(map[string]any{
			"action": "ALLOW", "create_allow_respond": true, "connection_state_type": "RESPOND_ONLY",
			"match_ip_sec_type": "MATCH_IP_SEC", "ip_version": "BOTH",
		})},
		{"weekly schedule", with(map[string]any{"schedule": map[string]any{
			"mode": "EVERY_WEEK", "repeat_on_days": []any{"sat"}, "time_all_day": true,
		}})},
		{"source matches networks", source(map[string]any{
			"matching_target": "NETWORK", "network_ids": []any{"net1", "net2"}, "match_opposite_networks": true,
		})},
		{"source matches clients", source(map[string]any{
			"matching_target": "CLIENT", "client_macs": []any{"00:00:5e:00:53:01"}, "match_mac": true,
		})},
		{"source uses an address group and a port group", source(map[string]any{
			"matching_target": "IP", "ip_group_id": "group1", "port_group_id": "group2",
			"port_matching_type": "OBJECT",
		})},
		{"source back to any", source(map[string]any{
			"port_matching_type": "ANY", "ip_group_id": "", "port_group_id": "",
		})},
		{"destination matches networks", destination(map[string]any{
			"matching_target": "NETWORK", "network_ids": []any{"net3"}, "match_opposite_networks": true,
			"match_opposite_ips": true, "match_opposite_ports": true,
		})},
		{"destination matches addresses", destination(map[string]any{
			"matching_target": "IP", "ips": []any{"203.0.113.10"},
		})},
		{"destination uses an address group and a port group", destination(map[string]any{
			"matching_target": "IP", "ip_group_id": "group4", "port_group_id": "group5",
			"port_matching_type": "OBJECT",
		})},
	})
}

// A schedule with no mode is sent as ALWAYS.
func TestFirewallPolicyCreateWithScheduleWithoutModeWire(t *testing.T) {
	c := newWireController(t, firewallPolicyCollection())
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	requireWire(t, "firewall_policy_create", c, r, []wireStep{
		{"create with a schedule that names no mode", merged(firewallPolicyBase(), map[string]any{
			"schedule": map[string]any{"time_all_day": true},
		})},
	})
}

// firewallPolicyControllerOwned fills the members only the controller assigns.
func firewallPolicyControllerOwned(body map[string]any) {
	source, _ := body["source"].(map[string]any)
	destination, _ := body["destination"].(map[string]any)
	source, destination = maps.Clone(source), maps.Clone(destination)
	maps.Copy(source, map[string]any{
		"matching_target_type": "LIST", "iid": "iid1", "match_opposite_iid": true,
		"mac": "00:00:5e:00:53:02", "macs": []any{"00:00:5e:00:53:03"}, "mac_group_id": "group3",
		"regions": []any{"NZ"}, "radius_user_ids": []any{"radius1"}, "ulp_user_ids": []any{"user1"},
		"ulp_user_group_ids": []any{"usergroup1"}, "wireguard_user_ids": []any{"peer1"},
	})
	maps.Copy(destination, map[string]any{
		"iid": "iid2", "match_opposite_iid": true, "regions": []any{"AU"}, "web_group_id": "web1",
	})
	body["source"], body["destination"] = source, destination
	body["index"], body["origin_id"], body["origin_type"] = 10000, "origin1", "port_forward"
	body["hits"], body["last_hit"] = 4, 1700000000
	body["icmp_typename"], body["icmp_v6_typename"] = "ANY", "ANY"
}

// Values the controller assigns are carried into later writes.
func TestFirewallPolicyControllerOwnedMembersWire(t *testing.T) {
	col := firewallPolicyCollection()
	col.store = firewallPolicyControllerOwned
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	config := merged(firewallPolicyBase(), map[string]any{
		"source": firewallPolicyEndpoint("zone1", map[string]any{"matching_target": "IP"}),
	})
	requireWire(t, "firewall_policy_owned", c, r, []wireStep{
		{"create", config},
		{"change one attribute", merged(config, map[string]any{"logging": true})},
	})
}

// firewallPolicyScheduleSent applies a change without a refresh and returns the
// schedule the update sent.
func firewallPolicyScheduleSent(t *testing.T, c *wireController, r *wireResource) any {
	t.Helper()
	config := merged(firewallPolicyBase(), map[string]any{"logging": true})
	diags, _ := r.tryApply(t, r.config(t, config))
	requireNoProtoErrors(t, "ApplyResourceChange", diags)
	writes := c.takeWrites()
	if len(writes) != 1 {
		t.Fatalf("%d writes, want one", len(writes))
	}
	schedule, _ := writes[0].Body["schedule"].(map[string]any)
	return schedule["mode"]
}

// State holding no schedule, as state from before the attribute does: the
// update sends the controller's own.
func TestFirewallPolicyUpdateReadsTheStoredSchedule(t *testing.T) {
	col := firewallPolicyCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	col.answer = func(doc map[string]any) { delete(doc, "schedule") }
	r.apply(t, firewallPolicyBase())
	c.takeWrites()
	col.answer = nil
	col.docs[0]["schedule"] = map[string]any{"mode": "EVERY_DAY", "time_all_day": true}
	if got := firewallPolicyScheduleSent(t, c, r); got != "EVERY_DAY" {
		t.Errorf("schedule.mode sent = %v, want the stored EVERY_DAY", got)
	}
}

func TestFirewallPolicyUpdateDefaultsAnUnreportedSchedule(t *testing.T) {
	col := firewallPolicyCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	col.answer = func(doc map[string]any) { delete(doc, "schedule") }
	r.apply(t, firewallPolicyBase())
	c.takeWrites()
	if got := firewallPolicyScheduleSent(t, c, r); got != "ALWAYS" {
		t.Errorf("schedule.mode sent = %v, want ALWAYS", got)
	}
}

// A schedule set in the UI is read into state and survives an update that does
// not mention it.
func TestFirewallPolicyUpdateKeepsAScheduleSetElsewhere(t *testing.T) {
	col := firewallPolicyCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	r.apply(t, firewallPolicyBase())
	c.takeWrites()
	want := map[string]any{
		"mode": "EVERY_WEEK", "repeat_on_days": []any{"mon"}, "time_all_day": false,
		"time_range_start": "09:00", "time_range_end": "17:30",
	}
	col.docs[0]["schedule"] = maps.Clone(want)
	r.refresh(t)
	var schedule map[string]tftypes.Value
	if err := r.attr(t, "schedule").As(&schedule); err != nil {
		t.Fatal(err)
	}
	if got := schedule["time_all_day"]; !got.Equal(tftypes.NewValue(tftypes.Bool, false)) {
		t.Errorf("schedule.time_all_day = %v, want false", got)
	}
	r.apply(t, merged(firewallPolicyBase(), map[string]any{"logging": true}))
	if got := c.takeWrites()[0].Body["schedule"]; !reflect.DeepEqual(got, want) {
		t.Errorf("schedule sent = %v, want %v", got, want)
	}
}

func firewallPolicyStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := firewallPolicyCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	r.apply(t, firewallPolicyFull())
	c.takeWrites()
	return col, c, r
}

// firewallPolicyStoredID is the id of the first policy the fake creates.
const firewallPolicyStoredID = "000000000000000000000001"

func TestFirewallPolicyImportPlansNothing(t *testing.T) {
	_, c, _ := firewallPolicyStored(t)
	r := newWireResource(t, c.url, "unifi_firewall_policy")
	r.importID(t, firewallPolicyStoredID)
	r.requireNoChanges(t, firewallPolicyFull())
}

func TestFirewallPolicyRemovedAttributesStay(t *testing.T) {
	_, _, r := firewallPolicyStored(t)
	config := merged(firewallPolicyBase(), map[string]any{"action": "BLOCK"})
	r.apply(t, config)
	r.requireAttr(t, "description", "web only")
	r.requireAttr(t, "protocol", "tcp")
	r.requireNoChanges(t, config)
}

func TestFirewallPolicyDroppedValueIsSeen(t *testing.T) {
	col, _, r := firewallPolicyStored(t)
	col.store = func(body map[string]any) { delete(body, "match_ip_sec_type") }
	config := merged(firewallPolicyFull(), map[string]any{"match_ip_sec_type": "MATCH_IP_SEC"})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a match_ip_sec_type the controller dropped plans nothing")
	}
}

func TestFirewallPolicyDriftIsSeen(t *testing.T) {
	col, _, r := firewallPolicyStored(t)
	col.docs[0]["logging"] = false
	if changes := r.changes(t, firewallPolicyFull()); len(changes) == 0 {
		t.Error("logging switched off on the controller plans nothing")
	}
}

func TestFirewallPolicyUnreportedValueIsDrift(t *testing.T) {
	col, _, r := firewallPolicyStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "description") }
	if changes := r.changes(t, firewallPolicyFull()); len(changes) == 0 {
		t.Error("a description the controller stopped reporting plans nothing")
	}
}

func TestFirewallPolicyUnmodelledKeySurvives(t *testing.T) {
	col, _, r := firewallPolicyStored(t)
	col.docs[0]["future_key"] = "kept"
	col.docs[0]["match_opposite_protocol"] = true
	r.apply(t, merged(firewallPolicyFull(), map[string]any{"description": "changed"}))
	if got := col.docs[0]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
	if got := col.docs[0]["match_opposite_protocol"]; got != true {
		t.Errorf("match_opposite_protocol = %v after an update, want true", got)
	}
}

func TestFirewallPolicyEmptyNestedListsPlanNothing(t *testing.T) {
	endpoint := func(side, zone, attribute string) map[string]any {
		return map[string]any{side: firewallPolicyEndpoint(zone, map[string]any{attribute: []any{}})}
	}
	for name, extra := range map[string]map[string]any{
		"source.ips":              endpoint("source", "zone1", "ips"),
		"source.network_ids":      endpoint("source", "zone1", "network_ids"),
		"source.client_macs":      endpoint("source", "zone1", "client_macs"),
		"destination.ips":         endpoint("destination", "zone2", "ips"),
		"destination.network_ids": endpoint("destination", "zone2", "network_ids"),
		"destination.web_domains": endpoint("destination", "zone2", "web_domains"),
		"schedule.repeat_on_days": {"schedule": map[string]any{"mode": "ALWAYS", "repeat_on_days": []any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newWireController(t, firewallPolicyCollection())
			r := newWireResource(t, c.url, "unifi_firewall_policy")
			config := merged(firewallPolicyBase(), extra)
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

// app_ids is a member of destination the provider does not model.
func TestFirewallPolicyUnmodelledDestinationMemberSurvives(t *testing.T) {
	col, _, r := firewallPolicyStored(t)
	col.docs[0]["destination"].(map[string]any)["app_ids"] = []any{5} //nolint:forcetypeassert // the fake holds what was sent
	r.apply(t, merged(firewallPolicyFull(), map[string]any{"description": "changed"}))
	destination := col.docs[0]["destination"].(map[string]any) //nolint:forcetypeassert // as above
	if _, ok := destination["app_ids"]; !ok {
		t.Error("destination.app_ids is gone after an update")
	}
}

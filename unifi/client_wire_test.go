package unifi

import (
	"maps"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
)

const clientMAC = "00:11:22:33:44:55"

func clientSiteCollections(site string) []*wireCollection {
	members := &wireCollection{
		path:   "/v2/api/site/" + site + "/network-members-groups",
		writes: "/v2/api/site/" + site + "/network-members-group",
		docs: []map[string]any{
			{"_id": "eeeeeeeeeeeeeeeeeeeeeee1", "name": "cameras", "members": []any{}, "type": "CLIENTS"},
			{"_id": "eeeeeeeeeeeeeeeeeeeeeee2", "name": "printers", "members": []any{}, "type": "CLIENTS"},
		},
	}
	members.answer = func(doc map[string]any) { doc["id"] = doc["_id"] }
	return []*wireCollection{
		{path: "/api/s/" + site + "/rest/user", v1: true},
		{path: "/api/s/" + site + "/rest/usergroup", v1: true, docs: []map[string]any{
			{"_id": "fffffffffffffffffffffff1", "name": "Default", "qos_rate_max_up": -1, "qos_rate_max_down": -1},
			{"_id": "fffffffffffffffffffffff2", "name": "slow", "qos_rate_max_up": 500, "qos_rate_max_down": 1000},
		}},
		members,
		{path: "/api/s/" + site + "/cmd/stamgr", v1: true, answer: func(doc map[string]any) {
			if macs, ok := doc["macs"].([]any); ok && len(macs) > 0 {
				doc["mac"] = macs[0]
			}
		}},
	}
}

func clientCollections() []*wireCollection {
	return append(clientSiteCollections("default"), clientSiteCollections("branch")...)
}

func clientWith(extra map[string]any) map[string]any {
	return merged(map[string]any{"mac": clientMAC}, extra)
}

func clientFull(extra map[string]any) map[string]any {
	return clientWith(merged(map[string]any{
		"name": "printer", "display_name": "Printer", "note": "second floor", "blocked": true,
		"fixed_ip": "10.0.0.9", "fixed_ap_mac": "00:11:22:33:44:66", "local_dns_record": "printer.example",
		"network_id": "net1", "allow_existing": false, "skip_forget_on_destroy": true,
	}, extra))
}

func clientSteps() []wireStep {
	return []wireStep{
		{"create with only the required attributes", clientWith(nil)},
		{"change one attribute", clientWith(map[string]any{"name": "printer"})},
		{"set the attributes outside the blocks", clientFull(nil)},
		{"unblock and take the other defaults", clientFull(map[string]any{
			"blocked": false, "allow_existing": true, "skip_forget_on_destroy": false,
		})},
		{"change every companion's value", clientFull(map[string]any{
			"fixed_ip": "10.0.0.10", "fixed_ap_mac": "AA:BB:CC:DD:EE:FF", "local_dns_record": "p.example", "network_id": "net2",
		})},
		{"empty the fixed address and the DNS record", clientFull(map[string]any{"fixed_ip": "", "local_dns_record": ""})},
		{"remove everything", clientWith(nil)},
		{"empty every other string", clientWith(map[string]any{
			"name": "", "display_name": "", "note": "", "network_id": "",
		})},
	}
}

func clientQoSSteps() []wireStep {
	rate := func(block map[string]any) map[string]any { return clientWith(map[string]any{"qos_rate": block}) }
	return []wireStep{
		{"create with a group that exists", rate(map[string]any{"name": "slow"})},
		{"re-rate that group", rate(map[string]any{"name": "slow", "max_up": 600, "max_down": 1200})},
		{"re-rate one direction", rate(map[string]any{"name": "slow", "max_up": 700, "max_down": 1200})},
		{"name a group that does not exist", rate(map[string]any{"name": "fast", "max_up": 9000, "max_down": 90000})},
		{"rates without a name", rate(map[string]any{"max_up": 100, "max_down": 200})},
		{"zero rates", rate(map[string]any{"name": "zero", "max_up": 0, "max_down": 0})},
		{"a group by id", rate(map[string]any{"id": "fffffffffffffffffffffff1"})},
		{"an empty id and name", rate(map[string]any{"id": "", "name": "", "max_up": 100, "max_down": 200})},
		{"remove the block", clientWith(map[string]any{"note": "attic"})},
	}
}

func clientGroupsSteps() []wireStep {
	groups := func(names ...any) map[string]any { return clientWith(map[string]any{"groups": names}) }
	return []wireStep{
		{"create with a group that exists", groups("cameras")},
		{"add one that exists", groups("cameras", "printers")},
		{"add two that do not", groups("cameras", "tablets", "phones")},
		{"keep one", groups("tablets")},
		{"remove the attribute", clientWith(map[string]any{"note": "attic"})},
		{"empty the list", groups()},
	}
}

func TestClientTraps(t *testing.T) {
	runWireTraps(t, "unifi_client", clientCollections, map[string]wireTrap{
		"groups emptied": {"", []map[string]any{
			clientWith(map[string]any{"groups": []any{"cameras"}}), clientWith(map[string]any{"groups": []any{}}),
		}},
		"qos_rate with an empty name": {"", []map[string]any{
			clientWith(map[string]any{"qos_rate": map[string]any{"name": "", "max_up": 100}}),
		}},
		"qos_rate for an empty block": {"", []map[string]any{clientWith(map[string]any{"qos_rate": map[string]any{}})}},
	})
}

func clientScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"client":        {steps: clientSteps()},
		"client_qos":    {steps: clientQoSSteps()},
		"client_groups": {steps: clientGroupsSteps()},
		"client_create_full": {steps: []wireStep{
			{"create with everything", clientFull(map[string]any{
				"groups":   []any{"cameras", "tablets"},
				"qos_rate": map[string]any{"name": "fast", "max_up": 9000, "max_down": 90000},
			})},
		}},
		"client_site": {steps: []wireStep{
			{"create in another site with new groups", clientWith(map[string]any{
				"site": "branch", "groups": []any{"tablets"}, "qos_rate": map[string]any{"max_up": 100},
			})},
			{"change one attribute", clientWith(map[string]any{
				"site": "branch", "groups": []any{"tablets"}, "qos_rate": map[string]any{"max_up": 100}, "name": "tablet",
			})},
		}},
	}
}

func TestClientWire(t *testing.T) {
	runWireScenarios(t, "unifi_client", clientCollections, clientScenarios())
}

func TestClientWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_client", map[string]string{
		`site=""`: "an empty site is the provider's own site, as if unset",
	}, clientScenarios())
}

// The host name and last address are the controller's to report, so an update
// leaves them out.
func TestClientReportedAttributesWire(t *testing.T) {
	collections := clientCollections()
	c := newWireController(t, collections...)
	r := newWireResource(t, c.url, "unifi_client")
	r.apply(t, clientWith(nil))
	c.takeWrites()
	collections[0].docs[0]["hostname"], collections[0].docs[0]["last_ip"] = "desk-pc", "10.0.0.77"
	r.refresh(t)
	requireWire(t, "client_reported", c, r, []wireStep{
		{"change one attribute", clientWith(map[string]any{"name": "printer"})},
	})
}

func clientFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_client", clientCollections, config}
}

func TestClientImportThenEmptyPlan(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"bare": clientWith(nil),
		"everything": clientFull(map[string]any{
			"groups": []any{"cameras"}, "qos_rate": map[string]any{"name": "slow", "max_up": 500, "max_down": 1000},
			"allow_existing": true, "skip_forget_on_destroy": false,
		}),
	} {
		t.Run(name, func(t *testing.T) {
			for _, handle := range []string{networkID, "default:" + networkID, clientMAC, "00:11:22:33:44:55"} {
				clientFixture(config).requireImport(t, handle)
			}
		})
	}
}

func TestClientUnmodelledKeySurvives(t *testing.T) {
	clientFixture(clientWith(nil)).requireUnmodelledKeySurvives(t, map[string]any{"name": "printer"})
}

// The controller keeps a value whose switch is off. A change of something else
// must not turn it on.
func TestClientSwitchesStayOff(t *testing.T) {
	col, _, r := clientFixture(clientWith(nil)).apply(t)
	off := map[string]any{"fixed_ap_enabled": false, "virtual_network_override_enabled": false}
	maps.Copy(col.docs[0], merged(off, map[string]any{
		"fixed_ap_mac": "00:11:22:33:44:66", "virtual_network_override_id": "net1",
	}))
	r.refresh(t)
	r.apply(t, clientWith(map[string]any{"name": "printer"}))
	for flag := range off {
		if col.docs[0][flag] != false {
			t.Errorf("renaming the client turned %s on", flag)
		}
	}
}

// Groups and limits set on the controller since the plan stay, when the
// configuration names neither.
func TestClientRenameKeepsGroupsSetSinceThePlan(t *testing.T) {
	groups, limit := []any{"eeeeeeeeeeeeeeeeeeeeeee1"}, "fffffffffffffffffffffff2"
	for name, held := range map[string]map[string]any{
		"none in state": {},
		"others in state": {
			"network_members_group_ids": []any{"eeeeeeeeeeeeeeeeeeeeeee2"}, "usergroup_id": "fffffffffffffffffffffff1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			col, _, r := clientFixture(clientWith(nil)).apply(t)
			maps.Copy(col.docs[0], held)
			r.refresh(t)
			col.docs[0]["network_members_group_ids"], col.docs[0]["usergroup_id"] = groups, limit
			r.tryApply(t, r.config(t, clientWith(map[string]any{"name": "printer"})))
			if got := col.docs[0]["network_members_group_ids"]; !reflect.DeepEqual(got, groups) {
				t.Errorf("network_members_group_ids = %v, want %v", got, groups)
			}
			if got := col.docs[0]["usergroup_id"]; got != limit {
				t.Errorf("usergroup_id = %v, want %v", got, limit)
			}
		})
	}
}

func TestClientDriftIsSeen(t *testing.T) {
	client := clientFixture(clientFull(map[string]any{
		"groups": []any{"cameras"}, "qos_rate": map[string]any{"name": "slow", "max_up": 500, "max_down": 1000},
	}))
	for attribute, change := range map[string]map[string]any{
		"name": {"name": "other"}, "blocked": {"blocked": false}, "fixed_ip": {"use_fixedip": false},
		"local_dns_record": {"local_dns_record_enabled": false}, "network_id": {"virtual_network_override_enabled": false},
		"fixed_ap_mac": {"fixed_ap_enabled": false},
		"groups":       {"network_members_group_ids": []any{"eeeeeeeeeeeeeeeeeeeeeee2"}},
		"qos_rate":     {"usergroup_id": "fffffffffffffffffffffff1"},
	} {
		client.requireDriftSeen(t, attribute, change)
	}
}

func TestClientDroppedValueIsSeen(t *testing.T) {
	client := clientFixture(clientFull(nil))
	client.requireDroppedValueSeen(t, "note", "note")
	client.requireDroppedValueSeen(t, "fixed_ip", "use_fixedip", "fixed_ip")
}

// A controller that leaves out blocked reports a client that is not blocked,
// and one that answers groups in its own order changed nothing.
func TestClientQuietAnswers(t *testing.T) {
	client := clientFixture(clientWith(map[string]any{"blocked": false, "groups": []any{"printers", "cameras"}}))
	col, _, r := client.apply(t)
	col.answer = func(doc map[string]any) {
		delete(doc, "blocked")
		doc["network_members_group_ids"] = []any{"eeeeeeeeeeeeeeeeeeeeeee1", "eeeeeeeeeeeeeeeeeeeeeee2"}
	}
	r.requireNoChanges(t, client.config)
	r.requireAttr(t, "blocked", false)
	r.requireAttr(t, "groups", []any{"printers", "cameras"})
}

// A group the site no longer lists shows up by id instead of vanishing.
func TestClientGroupWithoutAName(t *testing.T) {
	col, _, r := clientFixture(clientWith(nil)).apply(t)
	col.docs[0]["network_members_group_ids"] = []any{"eeeeeeeeeeeeeeeeeeeeeee9"}
	r.refresh(t)
	r.requireAttr(t, "groups", []any{"eeeeeeeeeeeeeeeeeeeeeee9"})
}

func TestClientDestroyWire(t *testing.T) {
	_, c, r := clientFixture(clientWith(nil)).apply(t)
	r.destroy(t)
	writes := c.takeWrites()
	if len(writes) != 1 || writes[0].Path != "/api/s/default/cmd/stamgr" || writes[0].Body["cmd"] != "forget-sta" ||
		!reflect.DeepEqual(writes[0].Body["macs"], []any{clientMAC}) {
		t.Errorf("the destroy sent %v, want one forget-sta for %s", writes, clientMAC)
	}
	_, c, r = clientFixture(clientWith(map[string]any{"skip_forget_on_destroy": true})).apply(t)
	r.destroy(t)
	if writes := c.takeWrites(); len(writes) != 0 {
		t.Errorf("skip_forget_on_destroy still sent %v", writes)
	}
}

// clientKnown is a site that has seen the client before and refuses to create
// it again.
func clientKnown() []*wireCollection {
	collections := clientCollections()
	collections[0].docs = []map[string]any{{
		"_id": "abababababababababababab", "mac": clientMAC, "note": "kept",
		"use_fixedip": true, "fixed_ip": "10.0.0.9", "usergroup_id": "fffffffffffffffffffffff2",
	}}
	collections[0].refuse = func(method string, _ map[string]any) string {
		if method == http.MethodPost {
			return "api.err.MacUsed"
		}
		return ""
	}
	return collections
}

func TestClientCreateAdoptsAKnownClient(t *testing.T) {
	collections := clientKnown()
	c := newWireController(t, collections...)
	r := newWireResource(t, c.url, "unifi_client")
	config := clientWith(map[string]any{"name": "printer", "local_dns_record": "printer.example"})
	r.apply(t, config)
	got := collections[0].docs[0]
	for wire, want := range map[string]any{
		"name": "printer", "local_dns_record": "printer.example", "local_dns_record_enabled": true,
		"note": "kept", "use_fixedip": true, "fixed_ip": "10.0.0.9", "usergroup_id": "fffffffffffffffffffffff2",
	} {
		if got[wire] != want {
			t.Errorf("%s = %v after the takeover, want %v", wire, got[wire], want)
		}
	}
	r.requireAttr(t, "id", "abababababababababababab")
	r.requireNoChanges(t, config)
}

// Taking over a blocked client unblocks it only when the configuration says so.
func TestClientCreateKeepsAKnownClientBlocked(t *testing.T) {
	for name, tc := range map[string]struct {
		config map[string]any
		want   bool
	}{
		"left out": {clientWith(nil), true},
		"false":    {clientWith(map[string]any{"blocked": false}), false},
	} {
		t.Run(name, func(t *testing.T) {
			collections := clientKnown()
			collections[0].docs[0]["blocked"] = true
			c := newWireController(t, collections...)
			r := newWireResource(t, c.url, "unifi_client")
			r.apply(t, tc.config)
			if got := collections[0].docs[0]["blocked"]; got != tc.want {
				t.Errorf("blocked = %v after the takeover, want %v", got, tc.want)
			}
			r.requireAttr(t, "blocked", tc.want)
			r.requireNoChanges(t, tc.config)
		})
	}
}

func TestClientCreateRefusesAKnownClient(t *testing.T) {
	c := newWireController(t, clientKnown()...)
	r := newWireResource(t, c.url, "unifi_client")
	diags, _ := r.tryApply(t, r.config(t, clientWith(map[string]any{"allow_existing": false})))
	if got := protoErrorText(diags); !strings.Contains(got, "api.err.MacUsed") {
		t.Errorf("got %q, want the controller's refusal", got)
	}
	if writes := c.takeWrites(); len(writes) > 1 {
		t.Errorf("sent %v after the refusal", writes[1:])
	}
}

func clientListCollections(infoStatus int) []*wireCollection {
	active := &wireCollection{path: "/v2/api/site/default/clients/active", status: infoStatus, docs: []map[string]any{
		{"user_id": "c1", "mac": "00:11:22:33:44:01", "network_name": "lab", "hostname": "seen"},
	}}
	collections := clientCollections()
	collections[0].docs = []map[string]any{
		{"_id": "c1", "mac": "00:11:22:33:44:01"},
		{
			"_id": "c2", "mac": "00:11:22:33:44:02", "name": "off", "network_id": "net1",
			"virtual_network_override_id": "net2", "virtual_network_override_enabled": false,
			"fixed_ip": "10.0.0.9", "use_fixedip": false,
		},
		{
			"_id": "c3", "mac": "00:11:22:33:44:03", "name": "on", "network_id": "net1",
			"virtual_network_override_id": "net2", "virtual_network_override_enabled": true,
			"fixed_ip": "10.0.0.9", "use_fixedip": true,
		},
	}
	return append(collections, active)
}

func clientFilter(name, value string) map[string]any {
	return map[string]any{"filter": []any{map[string]any{"name": name, "value": value}}}
}

// A client whose override is off is on the network it was seen on.
func TestClientListFiltersIgnoreDisabledValues(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		want        []string
	}{
		{"network_id", "net1", []string{"off"}},
		{"network_id", "net2", []string{"on"}},
		{"fixed_ip", "10.0.0.9", []string{"on"}},
	} {
		var names []string
		for _, result := range listResults(t, NewClientListResource(),
			lookupClient(t, clientListCollections(0)...), clientFilter(tc.name, tc.value)) {
			names = append(names, result.DisplayName)
		}
		if !reflect.DeepEqual(names, tc.want) {
			t.Errorf("%s = %s lists %q, want %q", tc.name, tc.value, names, tc.want)
		}
	}
}

// Without the active clients a filter on them cannot be answered, and a host
// name is only missing.
func TestClientListReportsAFailedLookup(t *testing.T) {
	list := func(status int, config map[string]any) (names []string, errors, warnings int) {
		for _, result := range listResults(t, NewClientListResource(), lookupClient(t, clientListCollections(status)...), config) {
			names = append(names, result.DisplayName)
			errors += result.Diagnostics.ErrorsCount()
			warnings += result.Diagnostics.WarningsCount()
		}
		return names, errors, warnings
	}
	if names, errors, _ := list(0, clientFilter("network_name", "lab")); errors != 0 || !reflect.DeepEqual(names, []string{"seen"}) {
		t.Errorf("network_name lists %q with %d errors, want the one client on it", names, errors)
	}
	if _, errors, _ := list(http.StatusForbidden, clientFilter("network_name", "lab")); errors != 1 {
		t.Errorf("a failed lookup behind a filter gives %d errors, want 1", errors)
	}
	if names, errors, warnings := list(http.StatusForbidden, nil); len(names) != 3 || errors != 0 || warnings != 1 {
		t.Errorf("a failed lookup without a filter lists %q with %d errors and %d warnings, want 3 clients and 1 warning",
			names, errors, warnings)
	}
}

func TestClientDataSourcesIgnoreDisabledValues(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		name    string
		flag    *bool
		network string
		address bool
	}{{"off", &off, "net1", false}, {"on", &on, "net2", true}, {"not reported", nil, "net2", true}} {
		values := clientListEntryValues(new(clientWithoutDisabled(ui.Client{
			NetworkID: new("net1"), VirtualNetworkOverrideID: new("net2"), VirtualNetworkOverrideEnabled: tc.flag,
			FixedIP: new("10.0.0.9"), UseFixedIP: tc.flag, FixedApMAC: new(clientMAC), FixedApEnabled: tc.flag,
			LocalDNSRecord: new("printer.example"), LocalDNSRecordEnabled: tc.flag,
		})), nil)
		if got := values["network_id"]; !got.Equal(types.StringValue(tc.network)) {
			t.Errorf("%s: network_id = %s, want %s", tc.name, got, tc.network)
		}
		for _, name := range []string{"fixed_ip", "fixed_ap_mac", "local_dns_record"} {
			if values[name].IsNull() == tc.address {
				t.Errorf("%s: %s = %s", tc.name, name, values[name])
			}
		}
	}
}

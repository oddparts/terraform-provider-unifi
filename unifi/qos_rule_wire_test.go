package unifi

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func qosRuleCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/qos-rules"}
}

func qosRuleBase() map[string]any {
	return map[string]any{
		"name": "guest limit", "objective": "LIMIT", "download_limit_kbps": 10000,
		"source":      map[string]any{"matching_target": "ANY"},
		"destination": map[string]any{"matching_target": "ANY"},
	}
}

func qosRuleFull() map[string]any {
	return map[string]any{
		"name": "guest limit", "enabled": false, "objective": "LIMIT_AND_PRIORITIZE",
		"wan_or_vpn_network_id": "wan1",
		"download_limit_kbps":   20000, "download_burst": "SHORT",
		"upload_limit_kbps": 5000, "upload_burst": "LONG",
		"source": map[string]any{"matching_target": "NETWORK", "network_ids": []any{"net1", "net2"}},
		"destination": map[string]any{
			"matching_target": "IP", "ips": []any{"203.0.113.10", "198.51.100.0/24"}, "port": "80,443",
		},
		"schedule": map[string]any{
			"mode": "CUSTOM", "date_start": "2030-01-01", "date_end": "2030-02-01",
			"repeat_on_days": []any{"mon", "fri"}, "time_all_day": false,
			"time_range_start": "09:00", "time_range_end": "24:00",
		},
	}
}

func TestQosRuleWire(t *testing.T) {
	c := newWireController(t, qosRuleCollection())
	r := newWireResource(t, c.url, "unifi_qos_rule")
	with := func(extra map[string]any) map[string]any { return merged(qosRuleBase(), extra) }
	to := func(destination map[string]any) map[string]any {
		return with(map[string]any{"destination": destination})
	}
	requireWire(t, "qos_rule", c, r, []wireStep{
		{"create with only the required attributes", qosRuleBase()},
		{"change one attribute", with(map[string]any{"download_limit_kbps": 15000})},
		{"set every optional attribute", qosRuleFull()},
		{"remove every optional attribute", qosRuleBase()},
		{"zero and false values", with(map[string]any{
			"enabled": false, "download_limit_kbps": 0, "upload_limit_kbps": 0,
			"download_burst": "OFF", "upload_burst": "OFF",
			"schedule": map[string]any{"mode": "ALWAYS", "time_all_day": false},
		})},
		{"prioritize clients on some days", map[string]any{
			"name": "guest limit", "objective": "PRIORITIZE",
			"source":      map[string]any{"matching_target": "CLIENT", "client_macs": []any{"00:00:5e:00:53:01"}},
			"destination": map[string]any{"matching_target": "ANY", "port_group_id": "group1"},
			"schedule":    map[string]any{"mode": "EVERY_WEEK", "repeat_on_days": []any{"sat"}, "time_all_day": true},
		}},
		{"run once", with(map[string]any{"schedule": map[string]any{
			"mode": "ONE_TIME_ONLY", "date": "2030-01-01", "time_range_start": "09:00", "time_range_end": "17:00",
		}})},
		{"match applications", to(map[string]any{"matching_target": "APP", "app_ids": []any{589885, 1310919}})},
		{"match application categories", to(map[string]any{"matching_target": "APP_CATEGORY", "app_category_ids": []any{4}})},
		{"match an address group", to(map[string]any{"matching_target": "IP", "ip_group_id": "group2"})},
		{"match an interface identifier", to(map[string]any{
			"matching_target": "IID", "iid": "::10/::ffff:ffff:ffff:ffff", "port": "443",
		})},
		{"match regions", to(map[string]any{"matching_target": "REGION", "regions": []any{"NZ", "AU"}})},
		{"match domains", to(map[string]any{"matching_target": "WEB", "web_domains": []any{"example.com"}})},
		{"match a domain group", to(map[string]any{"matching_target": "WEB", "web_group_id": "group3"})},
		{"match anything again", qosRuleBase()},
	})
}

// A removed limit, network or schedule leaves the stored rule.
func TestQosRuleRemovedAttributeIsCleared(t *testing.T) {
	col := qosRuleCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	r.apply(t, qosRuleFull())
	r.apply(t, qosRuleBase())
	for _, wire := range []string{"upload_limit_kbps", "wan_or_vpn_network"} {
		if got, ok := col.docs[0][wire]; ok {
			t.Errorf("the controller still stores %s = %v", wire, got)
		}
	}
	for _, wire := range []string{"download_burst", "upload_burst"} {
		if got := col.docs[0][wire]; got != "OFF" {
			t.Errorf("%s = %v after its removal, want OFF", wire, got)
		}
	}
	schedule, _ := col.docs[0]["schedule"].(map[string]any)
	if want := map[string]any{"mode": "ALWAYS", "time_all_day": false}; !maps.Equal(schedule, want) {
		t.Errorf("schedule = %v after its removal, want %v", schedule, want)
	}
	r.requireNoChanges(t, qosRuleBase())
}

// qosRuleStored is a rule as the controller answers it.
func qosRuleStored() map[string]any {
	return map[string]any{
		"_id": "000000000000000000000001", "name": "guest limit", "enabled": true, "objective": "LIMIT",
		"download_limit_kbps": 10000, "download_burst": "OFF", "upload_burst": "OFF", "index": 3, "predefined": false,
		"source":      map[string]any{"matching_target": "ANY"},
		"destination": map[string]any{"matching_target": "ANY", "port_matching_type": "ANY"},
		"schedule":    map[string]any{"mode": "ALWAYS"},
	}
}

func TestQosRuleImportPlansNothing(t *testing.T) {
	col := qosRuleCollection()
	col.docs = []map[string]any{qosRuleStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	r.importID(t, "000000000000000000000001")
	r.requireAttr(t, "index", 3)
	r.requireNoChanges(t, qosRuleBase())
}

// A schedule reads the same after an import as after an apply, whether the
// configuration states time_all_day = false or leaves it out, and whether the
// controller answers with false, empty values or no key at all.
func TestQosRuleScheduleSurvivesImport(t *testing.T) {
	times := map[string]any{"time_range_start": "09:00", "time_range_end": "17:00"}
	for mode, members := range map[string]map[string]any{
		"EVERY_DAY":     times,
		"EVERY_WEEK":    merged(times, map[string]any{"repeat_on_days": []any{"mon", "fri"}}),
		"ONE_TIME_ONLY": merged(times, map[string]any{"date": "2030-01-01"}),
		"CUSTOM": merged(times, map[string]any{
			"date_start": "2030-01-01", "date_end": "2030-02-01", "repeat_on_days": []any{"mon"},
		}),
	} {
		schedule := merged(members, map[string]any{"mode": mode})
		unset := merged(qosRuleBase(), map[string]any{"schedule": schedule})
		stated := merged(qosRuleBase(), map[string]any{"schedule": merged(schedule, map[string]any{"time_all_day": false})})
		for answer, extra := range map[string]map[string]any{
			"no key":       {},
			"false":        {"time_all_day": false},
			"empty values": {"time_all_day": false, "date": "", "date_start": "", "date_end": "", "repeat_on_days": []any{}},
		} {
			t.Run(mode+" answered with "+answer, func(t *testing.T) {
				col := qosRuleCollection()
				col.docs = []map[string]any{merged(qosRuleStored(), map[string]any{"schedule": merged(extra, schedule)})}
				c := newWireController(t, col)
				r := newWireResource(t, c.url, "unifi_qos_rule")
				r.importID(t, "000000000000000000000001")
				r.requireNoChanges(t, unset)
				r.requireNoChanges(t, stated)
			})
		}
	}
}

// Removing time_all_day turns it off, as the controller ignores the time range
// of an all-day schedule.
func TestQosRuleRemovedAllDayIsTurnedOff(t *testing.T) {
	col := qosRuleCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	schedule := map[string]any{"mode": "EVERY_WEEK", "repeat_on_days": []any{"mon"}}
	r.apply(t, merged(qosRuleBase(), map[string]any{"schedule": merged(schedule, map[string]any{"time_all_day": true})}))
	config := merged(qosRuleBase(), map[string]any{"schedule": merged(schedule, map[string]any{
		"time_range_start": "09:00", "time_range_end": "17:00",
	})})
	r.apply(t, config)
	stored, _ := col.docs[0]["schedule"].(map[string]any)
	if got := stored["time_all_day"]; got != false {
		t.Errorf("time_all_day = %v after its removal, want false", got)
	}
	r.requireNoChanges(t, config)
}

// State after an apply is what an import reads.
func TestQosRuleAppliedScheduleMatchesImport(t *testing.T) {
	c := newWireController(t, qosRuleCollection())
	config := merged(qosRuleBase(), map[string]any{"schedule": map[string]any{
		"mode": "EVERY_WEEK", "repeat_on_days": []any{"mon"}, "time_range_start": "09:00", "time_range_end": "17:00",
	}})
	applied := newWireResource(t, c.url, "unifi_qos_rule")
	applied.apply(t, config)
	imported := newWireResource(t, c.url, "unifi_qos_rule")
	imported.importID(t, "000000000000000000000001")
	if got, want := imported.attr(t, "schedule"), applied.attr(t, "schedule"); !got.Equal(want) {
		t.Errorf("schedule imported as %v, applied as %v", got, want)
	}
}

// Keys this provider does not model survive an update, nested ones included.
func TestQosRuleUnmodelledKeysSurvive(t *testing.T) {
	col := qosRuleCollection()
	stored := qosRuleStored()
	stored["future_key"] = "kept"
	stored["source"] = map[string]any{"matching_target": "ANY", "future_key": "kept"}
	col.docs = []map[string]any{stored}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	r.importID(t, "000000000000000000000001")
	r.apply(t, merged(qosRuleBase(), map[string]any{
		"download_limit_kbps": 20000,
		"source":              map[string]any{"matching_target": "NETWORK", "network_ids": []any{"net1"}},
	}))
	source, _ := col.docs[0]["source"].(map[string]any)
	if col.docs[0]["future_key"] != "kept" || source["future_key"] != "kept" {
		t.Errorf("an update dropped future_key: %v", col.docs[0])
	}
	if got := col.docs[0]["index"]; got != float64(3) && got != 3 {
		t.Errorf("index = %v after an update, want it kept", got)
	}
}

// Drift made on the controller reaches the plan.
func TestQosRuleDriftIsSeen(t *testing.T) {
	col := qosRuleCollection()
	col.docs = []map[string]any{qosRuleStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	r.importID(t, "000000000000000000000001")
	for wire, value := range map[string]any{
		"upload_limit_kbps": 100, "upload_burst": "LONG",
		"schedule": map[string]any{"mode": "EVERY_DAY", "time_range_start": "09:00", "time_range_end": "17:00"},
	} {
		col.docs[0] = merged(qosRuleStored(), map[string]any{wire: value})
		if changes := r.changes(t, qosRuleBase()); len(changes) == 0 {
			t.Errorf("%s changed on the controller and the plan is empty", wire)
		}
	}
}

// A value the controller drops is reported by name.
func TestQosRuleDroppedValueIsReported(t *testing.T) {
	col := qosRuleCollection()
	col.store = func(body map[string]any) { delete(body, "upload_limit_kbps") }
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_qos_rule")
	r.apply(t, qosRuleBase())
	diags, _ := r.tryApply(t, r.config(t, merged(qosRuleBase(), map[string]any{"upload_limit_kbps": 100})))
	if len(diags) != 1 || !strings.Contains(diags[0].Detail, "upload_limit_kbps") {
		t.Errorf("diagnostics = %v, want one naming upload_limit_kbps", diags)
	}
}

func TestQosRuleConfigIsValidated(t *testing.T) {
	c := newWireController(t, qosRuleCollection())
	r := newWireResource(t, c.url, "unifi_qos_rule")
	source := func(extra map[string]any) map[string]any { return map[string]any{"source": extra} }
	destination := func(extra map[string]any) map[string]any { return map[string]any{"destination": extra} }
	requireRefusedConfigs(t, r, qosRuleBase(), map[string]map[string]any{
		"a limit on a priority rule": {"objective": "PRIORITIZE"},
		"clients without a MAC":      source(map[string]any{"matching_target": "CLIENT"}),
		"networks on a client match": source(map[string]any{
			"matching_target": "CLIENT", "client_macs": []any{"00:00:5e:00:53:01"}, "network_ids": []any{"net1"},
		}),
		"an empty network list": source(map[string]any{"matching_target": "NETWORK", "network_ids": []any{}}),
		"addresses on any":      destination(map[string]any{"matching_target": "ANY", "ips": []any{"203.0.113.10"}}),
		"addresses and a group": destination(map[string]any{
			"matching_target": "IP", "ips": []any{"203.0.113.10"}, "ip_group_id": "group1",
		}),
		"a port and a port group": destination(map[string]any{
			"matching_target": "ANY", "port": "443", "port_group_id": "group1",
		}),
	})
	for name, config := range map[string]map[string]any{"base": qosRuleBase(), "full": qosRuleFull()} {
		if problems := configErrors(t, r, config); len(problems) > 0 {
			t.Errorf("%s is refused: %v", name, problems)
		}
	}
}

// requireRefusedConfigs overlays each case on base and expects a config error.
func requireRefusedConfigs(t *testing.T, r *wireResource, base map[string]any, cases map[string]map[string]any) {
	t.Helper()
	for name, extra := range cases {
		if len(configErrors(t, r, merged(base, extra))) == 0 {
			t.Errorf("%s is accepted", name)
		}
	}
}

func configErrors(t *testing.T, r *wireResource, set map[string]any) []string {
	t.Helper()
	resp, err := r.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, set)),
	})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}
	var problems []string
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			problems = append(problems, d.Summary+": "+d.Detail)
		}
	}
	return problems
}

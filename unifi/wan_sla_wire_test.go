package unifi

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func wanSlaCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/wan-slas"}
}

// wanSlaMonitor is an ICMP monitor of target with extra laid over it.
func wanSlaMonitor(target string, extra map[string]any) map[string]any {
	return merged(map[string]any{
		"type": "ICMP", "target": target, "interval": 10, "time_period": 60,
		"alert": map[string]any{"threshold_policy": "any", "loss_threshold": 5},
	}, extra)
}

func wanSlaBase(monitors ...any) map[string]any {
	if len(monitors) == 0 {
		monitors = []any{wanSlaMonitor("192.0.2.1", nil)}
	}
	return map[string]any{"name": "fiber", "monitor_health_type": "ALL", "monitors": monitors}
}

func wanSlaFull() map[string]any {
	return merged(wanSlaBase(
		wanSlaMonitor("192.0.2.1", map[string]any{"alert": map[string]any{
			"threshold_policy": "any-two", "latency_threshold": 100, "jitter_threshold": 30, "loss_threshold": 5,
		}}),
		wanSlaMonitor("198.51.100.53", map[string]any{"type": "DNS", "domain": "example.com"}),
	), map[string]any{"monitor_health_type": "CUSTOM", "monitor_down_threshold": 2})
}

func TestWanSlaWire(t *testing.T) {
	c := newWireController(t, wanSlaCollection())
	r := newWireResource(t, c.url, "unifi_wan_sla")
	requireWire(t, "wan_sla", c, r, []wireStep{
		{"create with only the required attributes", wanSlaBase()},
		{"change one attribute", merged(wanSlaBase(), map[string]any{"name": "fibre"})},
		{"set every optional attribute", wanSlaFull()},
		{"change one monitor", merged(wanSlaFull(), map[string]any{"monitors": []any{
			wanSlaMonitor("192.0.2.1", map[string]any{"interval": 5, "time_period": 30}),
			wanSlaMonitor("198.51.100.53", map[string]any{"type": "DNS", "domain": "example.net"}),
		}})},
		{"remove every optional attribute", wanSlaBase()},
		{"zero thresholds", wanSlaBase(wanSlaMonitor("192.0.2.1", map[string]any{"alert": map[string]any{
			"threshold_policy": "all", "latency_threshold": 0, "jitter_threshold": 0, "loss_threshold": 0,
		}}))},
	})
}

// A removed threshold leaves the stored profile.
func TestWanSlaRemovedAttributeIsCleared(t *testing.T) {
	col := wanSlaCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan_sla")
	r.apply(t, wanSlaFull())
	r.apply(t, wanSlaBase())
	if got, ok := col.docs[0]["monitor_down_threshold"]; ok {
		t.Errorf("the controller still stores monitor_down_threshold = %v", got)
	}
	r.requireNoChanges(t, wanSlaBase())
}

// wanSlaStored is a profile as the controller answers it.
func wanSlaStored() map[string]any {
	monitor := func(id int, target string) map[string]any {
		return wanSlaMonitor(target, map[string]any{"monitor_id": id})
	}
	return merged(wanSlaBase(monitor(7, "192.0.2.1"), monitor(8, "192.0.2.2")),
		map[string]any{"_id": "000000000000000000000001"})
}

func TestWanSlaImportPlansNothing(t *testing.T) {
	col := wanSlaCollection()
	col.docs = []map[string]any{wanSlaStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan_sla")
	r.importID(t, "000000000000000000000001")
	r.requireNoChanges(t, wanSlaBase(wanSlaMonitor("192.0.2.1", nil), wanSlaMonitor("192.0.2.2", nil)))
}

// The monitors are written whole, so each keeps its number when they move.
func TestWanSlaMonitorKeepsItsNumber(t *testing.T) {
	col := wanSlaCollection()
	stored := wanSlaStored()
	stored["future_key"] = "kept"
	col.docs = []map[string]any{stored}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan_sla")
	r.importID(t, "000000000000000000000001")
	r.apply(t, wanSlaBase(
		wanSlaMonitor("192.0.2.3", nil), wanSlaMonitor("192.0.2.2", nil), wanSlaMonitor("192.0.2.1", nil)))
	var got []any
	monitors, _ := col.docs[0]["monitors"].([]any)
	for _, monitor := range monitors {
		members, _ := monitor.(map[string]any)
		got = append(got, members["monitor_id"])
	}
	if want := []any{nil, 8.0, 7.0}; !slices.Equal(got, want) {
		t.Errorf("monitor ids = %v, want %v", got, want)
	}
	if col.docs[0]["future_key"] != "kept" {
		t.Errorf("an update dropped future_key: %v", col.docs[0])
	}
}

// Drift made on the controller reaches the plan.
func TestWanSlaDriftIsSeen(t *testing.T) {
	col := wanSlaCollection()
	col.docs = []map[string]any{wanSlaStored()}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan_sla")
	r.importID(t, "000000000000000000000001")
	config := wanSlaBase(wanSlaMonitor("192.0.2.1", nil), wanSlaMonitor("192.0.2.2", nil))
	for wire, value := range map[string]any{
		"monitor_health_type": "ANY", "monitor_down_threshold": 1,
		"monitors": []any{wanSlaMonitor("192.0.2.1", map[string]any{"interval": 20})},
	} {
		col.docs[0] = merged(wanSlaStored(), map[string]any{wire: value})
		if changes := r.changes(t, config); len(changes) == 0 {
			t.Errorf("%s changed on the controller and the plan is empty", wire)
		}
	}
}

// A value the controller drops is reported by name.
func TestWanSlaDroppedValueIsReported(t *testing.T) {
	col := wanSlaCollection()
	col.store = func(body map[string]any) { delete(body, "monitor_down_threshold") }
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan_sla")
	diags, _ := r.tryApply(t, r.config(t, wanSlaFull()))
	if len(diags) != 1 || !strings.Contains(diags[0].Detail, "monitor_down_threshold") {
		t.Errorf("diagnostics = %v, want one naming monitor_down_threshold", diags)
	}
}

func TestWanSlaConfigIsValidated(t *testing.T) {
	c := newWireController(t, wanSlaCollection())
	r := newWireResource(t, c.url, "unifi_wan_sla")
	monitors := func(list ...any) map[string]any { return map[string]any{"monitors": list} }
	var many []any
	for _, last := range strings.Split("1 2 3 4 5 6 7 8 9 10 11", " ") {
		many = append(many, wanSlaMonitor("192.0.2."+last, nil))
	}
	slow := map[string]any{"threshold_policy": "any", "latency_threshold": 1001}
	requireRefusedConfigs(t, r, wanSlaBase(), map[string]map[string]any{
		"no monitors":                    monitors(),
		"eleven monitors":                monitors(many...),
		"a custom type with no count":    {"monitor_health_type": "CUSTOM"},
		"a count of zero":                {"monitor_health_type": "CUSTOM", "monitor_down_threshold": 0},
		"a count above the monitors":     {"monitor_health_type": "CUSTOM", "monitor_down_threshold": 2},
		"the same monitor twice":         monitors(wanSlaMonitor("192.0.2.1", nil), wanSlaMonitor("192.0.2.1", nil)),
		"a period of two intervals":      monitors(wanSlaMonitor("192.0.2.1", map[string]any{"time_period": 20})),
		"a period under the latency too": monitors(wanSlaMonitor("192.0.2.1", map[string]any{"time_period": 22, "alert": slow})),
	})
	accepted := map[string]map[string]any{
		"base": wanSlaBase(), "full": wanSlaFull(), "ten monitors": wanSlaBase(many[:10]...),
		"one target for both types": wanSlaBase(
			wanSlaMonitor("192.0.2.1", nil), wanSlaMonitor("192.0.2.1", map[string]any{"type": "DNS"})),
		"the shortest period": wanSlaBase(wanSlaMonitor("192.0.2.1", map[string]any{"time_period": 23, "alert": slow})),
	}
	for _, name := range slices.Sorted(maps.Keys(accepted)) {
		if problems := configErrors(t, r, accepted[name]); len(problems) > 0 {
			t.Errorf("%s is refused: %v", name, problems)
		}
	}
}

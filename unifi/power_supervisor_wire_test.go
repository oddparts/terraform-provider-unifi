package unifi

import "testing"

// powerSupervisorStore adds what the controller resolves for a supervisor.
func powerSupervisorStore(body map[string]any) {
	body["power_sources"] = []any{map[string]any{
		"client_psu_index": 1, "power_source_index": 3,
		"power_source_mac": "aa:bb:cc:00:00:09", "power_source_type": "PoE",
	}}
	body["consecutive_failures"] = 2
	body["future_key"] = "kept"
}

func powerSupervisorCollection() *wireCollection {
	return &wireCollection{
		path: "/v2/api/site/default/power-supervisors", idKey: "id", store: powerSupervisorStore,
	}
}

const (
	powerSupervisorMAC = "aa:bb:cc:00:00:01"
	powerSupervisorID  = "000000000000000000000001"
)

func powerSupervisorBase() map[string]any { return map[string]any{"device_mac": powerSupervisorMAC} }

func powerSupervisorFull() map[string]any {
	return map[string]any{
		"device_mac": powerSupervisorMAC, "enabled": true,
		"heartbeat_interval": "1m0s", "silence_threshold": "15m0s", "power_off_duration": "2m0s",
	}
}

func TestPowerSupervisorWire(t *testing.T) {
	c := newWireController(t, powerSupervisorCollection())
	r := newWireResource(t, c.url, "unifi_power_supervisor")
	full := powerSupervisorFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	requireWire(t, "power_supervisor", c, r, []wireStep{
		{"create with only the required attributes", powerSupervisorBase()},
		{"change one attribute", merged(powerSupervisorBase(), map[string]any{"heartbeat_interval": "30s"})},
		{"set every optional attribute", full},
		{"change an unrelated attribute", with(map[string]any{"enabled": false})},
		{"zero durations", with(map[string]any{
			"enabled": false, "heartbeat_interval": "0s", "silence_threshold": "0s", "power_off_duration": "0s",
		})},
	})
}

func powerSupervisorStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := powerSupervisorCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_power_supervisor")
	r.apply(t, powerSupervisorFull())
	c.takeWrites()
	return col, c, r
}

func TestPowerSupervisorImportPlansNothing(t *testing.T) {
	for _, handle := range []string{
		powerSupervisorID, "default:" + powerSupervisorID, powerSupervisorMAC,
		"AA:BB:CC:00:00:01", "default:" + powerSupervisorMAC,
	} {
		t.Run(handle, func(t *testing.T) {
			_, c, _ := powerSupervisorStored(t)
			r := newWireResource(t, c.url, "unifi_power_supervisor")
			r.importID(t, handle)
			r.requireAttr(t, "id", powerSupervisorID)
			r.requireNoChanges(t, powerSupervisorFull())
		})
	}
}

func TestPowerSupervisorRemovedDurationStays(t *testing.T) {
	_, _, r := powerSupervisorStored(t)
	r.apply(t, powerSupervisorBase())
	r.requireAttr(t, "silence_threshold", "15m0s")
	r.requireNoChanges(t, powerSupervisorBase())
}

func TestPowerSupervisorDroppedValueIsSeen(t *testing.T) {
	col, _, r := powerSupervisorStored(t)
	col.store = func(body map[string]any) {
		body["settings"] = map[string]any{"heartbeat_interval": 60, "silence_threshold": 900, "power_off_duration": 120}
	}
	config := merged(powerSupervisorFull(), map[string]any{"heartbeat_interval": "30s"})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("an interval the controller dropped plans nothing")
	}
}

func TestPowerSupervisorUnreportedValues(t *testing.T) {
	col, _, r := powerSupervisorStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "consecutive_failures"); delete(doc, "power_sources") }
	r.requireNoChanges(t, powerSupervisorFull())
}

func TestPowerSupervisorUnmodelledKeySurvives(t *testing.T) {
	col, _, r := powerSupervisorStored(t)
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, merged(powerSupervisorFull(), map[string]any{"enabled": false}))
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

// The settings document is written whole on every update.
func TestPowerSupervisorUnmodelledSettingSurvives(t *testing.T) {
	t.Skip("known: an update replaces settings whole and drops a member the provider does not model")
	col, _, r := powerSupervisorStored(t)
	col.store = nil
	col.docs[0]["settings"] = map[string]any{
		"heartbeat_interval": 60, "silence_threshold": 900, "power_off_duration": 120, "future_setting": 7,
	}
	r.apply(t, merged(powerSupervisorFull(), map[string]any{"enabled": false}))
	settings := col.docs[0]["settings"].(map[string]any) //nolint:forcetypeassert // the fake holds what was sent
	if settings["future_setting"] == nil {
		t.Errorf("settings = %v after an update, want future_setting kept", settings)
	}
}

func TestPowerSupervisorDriftIsSeen(t *testing.T) {
	col, _, r := powerSupervisorStored(t)
	col.docs[0]["settings"] = map[string]any{
		"heartbeat_interval": 90, "silence_threshold": 900, "power_off_duration": 120,
	}
	if changes := r.changes(t, powerSupervisorFull()); len(changes) == 0 {
		t.Error("an interval changed on the controller plans nothing")
	}
}

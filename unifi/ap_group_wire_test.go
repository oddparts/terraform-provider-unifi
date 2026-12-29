package unifi

import "testing"

func apGroupWireCollection() *wireCollection {
	return &wireCollection{
		path: "/v2/api/site/default/apgroups",
		store: func(body map[string]any) {
			body["external_id"] = "ext-1"
			body["attr_no_delete"] = false
			body["future_key"] = "kept"
		},
	}
}

func apGroupWireConfig(name string, macs ...any) map[string]any {
	return map[string]any{"name": name, "device_macs": append([]any{}, macs...)}
}

func TestAPGroupWire(t *testing.T) {
	c := newWireController(t, apGroupWireCollection())
	r := newWireResource(t, c.url, "unifi_ap_group")
	requireWire(t, "ap_group", c, r, []wireStep{
		{"create with only the required attributes", apGroupWireConfig("lab")},
		{"change one attribute", apGroupWireConfig("lab2")},
		{"add MACs in other spellings", apGroupWireConfig("lab2", "AA-BB-CC-00-00-01", "AA:BB:CC:00:00:02")},
		{"rename with the MACs unchanged", apGroupWireConfig("lab3", "AA-BB-CC-00-00-01", "AA:BB:CC:00:00:02")},
		{"remove one MAC", apGroupWireConfig("lab3", "aa:bb:cc:00:00:02")},
		{"empty the set", apGroupWireConfig("lab3")},
	})
}

func TestAPGroupCreateWithMACsWire(t *testing.T) {
	c := newWireController(t, apGroupWireCollection())
	r := newWireResource(t, c.url, "unifi_ap_group")
	requireWire(t, "ap_group_create", c, r, []wireStep{
		{"create with MACs", apGroupWireConfig("lab", "AA-BB-CC-00-00-01")},
	})
}

const apGroupWireID = "000000000000000000000001"

func apGroupWireStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := apGroupWireCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_ap_group")
	r.apply(t, apGroupWireConfig("lab", "aa:bb:cc:00:00:01"))
	return col, c, r
}

func TestAPGroupImportPlansNothing(t *testing.T) {
	_, c, _ := apGroupWireStored(t)
	r := newWireResource(t, c.url, "unifi_ap_group")
	r.importID(t, apGroupWireID)
	r.requireNoChanges(t, apGroupWireConfig("lab", "aa:bb:cc:00:00:01"))
}

// An imported MAC is held in the controller's spelling; another spelling of it
// is at most one update away from an empty plan.
func TestAPGroupImportThenOtherSpelling(t *testing.T) {
	_, c, _ := apGroupWireStored(t)
	r := newWireResource(t, c.url, "unifi_ap_group")
	r.importID(t, apGroupWireID)
	config := apGroupWireConfig("lab", "AA-BB-CC-00-00-01")
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestAPGroupDroppedValueIsSeen(t *testing.T) {
	col, _, r := apGroupWireStored(t)
	col.store = func(body map[string]any) { body["device_macs"] = []any{} }
	config := apGroupWireConfig("lab", "aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02")
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("MACs the controller dropped plan nothing")
	}
}

func TestAPGroupUnreportedExternalID(t *testing.T) {
	col, _, r := apGroupWireStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "external_id") }
	r.requireNoChanges(t, apGroupWireConfig("lab", "aa:bb:cc:00:00:01"))
}

func TestAPGroupUnmodelledKeySurvives(t *testing.T) {
	col, _, r := apGroupWireStored(t)
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, apGroupWireConfig("lab2", "aa:bb:cc:00:00:01"))
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestAPGroupDriftIsSeen(t *testing.T) {
	col, _, r := apGroupWireStored(t)
	col.docs[0]["device_macs"] = []any{"aa:bb:cc:00:00:09"}
	if changes := r.changes(t, apGroupWireConfig("lab", "aa:bb:cc:00:00:01")); len(changes) == 0 {
		t.Error("a MAC changed on the controller plans nothing")
	}
}

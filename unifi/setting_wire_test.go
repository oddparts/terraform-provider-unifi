package unifi

import (
	"bytes"
	"encoding/json"
	"testing"
)

// settingDoc is one stored settings section.
func settingDoc(key string, members map[string]any) map[string]any {
	return merged(map[string]any{"_id": deviceID, "key": key}, members)
}

func settingCollection(docs ...map[string]any) *wireCollection {
	if docs[0]["key"] == "ipsec" {
		return &wireCollection{path: "/v2/api/site/default/settings", postMerges: true, docs: docs}
	}
	return &wireCollection{
		path: "/api/s/default/get/setting", writes: "/api/s/default/set/setting", v1: true, docs: docs,
	}
}

// requireSettingWire records the writes of one section, each step giving the
// section's configured members.
func requireSettingWire(t *testing.T, section string, col *wireCollection, steps []wireStep) {
	t.Helper()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_setting")
	for i := range steps {
		steps[i].config = map[string]any{section: steps[i].config}
	}
	requireWire(t, "setting_"+section, c, r, steps)
}

// settingSameJSON compares values that may differ only in how JSON decoded them.
func settingSameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		t.Fatalf("encode: %v, %v", errA, errB)
	}
	return bytes.Equal(x, y)
}

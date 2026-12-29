package unifi

import "testing"

func ntpCollection() *wireCollection {
	return &wireCollection{
		path: "/api/s/default/get/setting", writes: "/api/s/default/set/setting", v1: true,
		docs: []map[string]any{{
			"_id": deviceID, "key": "ntp", "setting_preference": "auto", "ntp_server_3": "stored.example",
		}},
	}
}

func TestSettingNtpWire(t *testing.T) {
	c := newWireController(t, ntpCollection())
	r := newWireResource(t, c.url, "unifi_setting")
	ntp := func(members map[string]any) map[string]any { return map[string]any{"ntp": members} }
	requireWire(t, "setting_ntp", c, r, []wireStep{
		{"adopt the section with one member", ntp(map[string]any{"ntp_server_1": "a.example"})},
		{"set more members", ntp(map[string]any{
			"ntp_server_1": "a.example", "ntp_server_2": "b.example", "setting_preference": "manual",
		})},
		{"empty one member", ntp(map[string]any{
			"ntp_server_1": "a.example", "ntp_server_2": "", "setting_preference": "manual",
		})},
	})
}

// A value the controller drops is reported, not written to state as stored.
func TestSettingNtpDroppedValueIsReported(t *testing.T) {
	col := ntpCollection()
	col.store = func(body map[string]any) { delete(body, "ntp_server_1") }
	r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
	diags, inconsistent := r.tryApply(t, r.config(t, map[string]any{"ntp": map[string]any{"ntp_server_1": "a.example"}}))
	if len(diags) == 0 && len(inconsistent) == 0 {
		t.Error("the controller dropped ntp_server_1 and the apply reported success")
	}
}

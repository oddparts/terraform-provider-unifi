package unifi

import (
	"strings"
	"testing"
)

// usg and ips each keep some members in a second document.
func TestSettingSecondDocumentTraps(t *testing.T) {
	whitelist := func(value string) []any {
		return []any{map[string]any{"direction": "src", "mode": "ip", "value": value}}
	}
	for _, tc := range []struct {
		section, document, member, wire string
		value, changed, drift           any
		stored                          map[string]any
	}{
		{
			section: "usg", document: "usg_geo", member: "geo_ip_filtering_countries", wire: "ip_filtering",
			value: "AQ", changed: "NZ", drift: map[string]any{"countries": "AU"},
			stored: map[string]any{},
		},
		{
			section: "ips", document: "ips_suppression", member: "suppression_whitelist", wire: "whitelist",
			value: whitelist("10.0.0.10"), changed: whitelist("10.0.0.11"), drift: []any{},
			stored: map[string]any{"alerts": []any{map[string]any{"category": "stored"}}},
		},
	} {
		config := func(value any) map[string]any {
			return map[string]any{tc.section: map[string]any{tc.member: value}}
		}
		setup := func(t *testing.T) (map[string]any, *wireCollection, *wireController, *wireResource) {
			t.Helper()
			doc := settingDoc(tc.document, merged(map[string]any{"future_key": "kept"}, tc.stored))
			doc["_id"] = "second-document"
			col := settingCollection(settingDoc(tc.section, nil), doc)
			c := newWireController(t, col)
			return doc, col, c, newWireResource(t, c.url, "unifi_setting")
		}
		t.Run(tc.document+" dropped value is reported", func(t *testing.T) {
			_, col, _, r := setup(t)
			col.store = func(body map[string]any) { delete(body, tc.wire) }
			diags, inconsistent := r.tryApply(t, r.config(t, config(tc.value)))
			if len(diags) == 0 && len(inconsistent) == 0 {
				t.Errorf("the controller dropped %s and the apply reported success", tc.wire)
			}
		})
		t.Run(tc.document+" unmodelled key survives", func(t *testing.T) {
			doc, _, c, r := setup(t)
			r.apply(t, config(tc.value))
			r.apply(t, config(tc.changed))
			if got := doc["future_key"]; got != "kept" {
				t.Errorf("future_key = %v after an update, want it kept", got)
			}
			for _, w := range c.takeWrites() {
				if _, sent := w.Body["future_key"]; sent {
					t.Errorf("%s sent the key this provider does not model", w.Path)
				}
			}
		})
		t.Run(tc.document+" drift is seen", func(t *testing.T) {
			doc, _, _, r := setup(t)
			r.apply(t, config(tc.value))
			r.requireNoChanges(t, config(tc.value))
			doc[tc.wire] = tc.drift
			if len(r.changes(t, config(tc.value))) == 0 {
				t.Errorf("%s changed on the controller and the plan is empty", tc.wire)
			}
		})
		t.Run(tc.document+" is left alone when unconfigured", func(t *testing.T) {
			_, _, c, r := setup(t)
			r.apply(t, map[string]any{tc.section: map[string]any{}})
			r.refresh(t)
			r.apply(t, map[string]any{tc.section: map[string]any{}})
			if got := members(t, r.attr(t, tc.section))[tc.member]; !got.IsNull() {
				t.Errorf("state holds %s = %s, which nobody configured", tc.member, got)
			}
			if writes := c.takeWrites(); len(writes) != 0 {
				t.Errorf("writes = %v, want none", writes)
			}
		})
	}
}

// A controller older than the second document answers it with a 404. The apply
// has to say so, and a plan without its members has to work.
func TestSettingSecondDocumentMissing(t *testing.T) {
	for section, config := range map[string]map[string]any{
		"usg": {"geo_ip_filtering_countries": "AQ"},
		"ips": {"suppression_whitelist": []any{map[string]any{"direction": "src", "mode": "ip", "value": "10.0.0.10"}}},
	} {
		c := newWireController(t, settingCollection(settingDoc(section, nil)))
		r := newWireResource(t, c.url, "unifi_setting")
		diags, _ := r.tryApply(t, r.config(t, map[string]any{section: config}))
		if text := protoErrorText(diags); !strings.Contains(text, "Not Supported By This Controller") {
			t.Errorf("%s: the apply reported %q, want that the controller does not support it", section, text)
		}
		r = newWireResource(t, c.url, "unifi_setting")
		without := map[string]any{section: map[string]any{}}
		r.apply(t, without)
		r.requireNoChanges(t, without)
	}
}

package unifi

import (
	"slices"
	"testing"
)

func settingSectionsCollection() *wireCollection {
	return settingCollection(
		settingDoc("locale", map[string]any{"timezone": "Etc/UTC"}),
		settingDoc("country", map[string]any{"code": 840}),
		merged(settingDoc("igmp_snooping", map[string]any{"querier_mode": "OFF"}), map[string]any{"_id": "igmp-doc"}),
		merged(settingDoc("ntp", nil), map[string]any{"_id": "ntp-doc"}),
	)
}

// Only a section with a change is written.
func TestSettingTwoSectionsWire(t *testing.T) {
	c := newWireController(t, settingSectionsCollection())
	r := newWireResource(t, c.url, "unifi_setting")
	config := func(zone, server string) map[string]any {
		return map[string]any{
			"locale": map[string]any{"timezone": zone},
			"ntp":    map[string]any{"ntp_server_1": server},
		}
	}
	requireWire(t, "setting_two_sections", c, r, []wireStep{
		{"adopt both sections", config("Pacific/Auckland", "a.example")},
		{"change one", config("Europe/London", "a.example")},
		{"change both", config("Etc/UTC", "b.example")},
	})
}

// A removed section is not written again, though a computed one stays in the plan.
func TestSettingRemovedSectionWire(t *testing.T) {
	c := newWireController(t, settingSectionsCollection())
	r := newWireResource(t, c.url, "unifi_setting")
	zone := func(z string) map[string]any { return map[string]any{"timezone": z} }
	requireWire(t, "setting_removed_section", c, r, []wireStep{
		{"adopt four sections", map[string]any{
			"locale": zone("Pacific/Auckland"), "country": map[string]any{"code": 554},
			"ntp":           map[string]any{"ntp_server_1": "a.example"},
			"igmp_snooping": map[string]any{"enabled": true},
		}},
		{"remove a section and change another", map[string]any{
			"locale": zone("Europe/London"), "country": map[string]any{"code": 554},
			"igmp_snooping": map[string]any{"enabled": true},
		}},
		{"remove a section with a required member", map[string]any{
			"locale": zone("Etc/UTC"), "igmp_snooping": map[string]any{"enabled": true},
		}},
		{"remove a section that is not computed", map[string]any{"locale": zone("Europe/Paris")}},
	})
}

// A setting changed in the UI after the plan survives an apply that does not
// change it: in another section, in the same one, and in a removed one.
func TestSettingChangedInTheUISurvives(t *testing.T) {
	col := settingSectionsCollection()
	r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
	stored := func(key string) map[string]any {
		return col.docs[slices.IndexFunc(col.docs, func(doc map[string]any) bool { return doc["key"] == key })]
	}
	r.apply(t, map[string]any{
		"locale":        map[string]any{"timezone": "Etc/UTC"},
		"country":       map[string]any{"code": 554},
		"igmp_snooping": map[string]any{"enabled": true, "querier_mode": "OFF"},
		"ntp":           map[string]any{"ntp_server_1": "a.example", "ntp_server_2": "b.example"},
	})
	r.afterPlan = func() {
		stored("country")["code"] = 840
		stored("igmp_snooping")["querier_mode"] = "AUTO"
		stored("ntp")["ntp_server_1"] = "theirs.example"
	}
	after := map[string]any{
		"locale":        map[string]any{"timezone": "Europe/London"},
		"igmp_snooping": map[string]any{"enabled": true, "querier_mode": "OFF"},
		"ntp":           map[string]any{"ntp_server_1": "a.example", "ntp_server_2": "c.example"},
	}
	r.apply(t, after)
	for _, want := range []struct {
		key, member string
		value       any
	}{
		{"locale", "timezone", "Europe/London"},
		{"country", "code", 840},
		{"igmp_snooping", "querier_mode", "AUTO"},
		{"ntp", "ntp_server_1", "theirs.example"},
		{"ntp", "ntp_server_2", "c.example"},
	} {
		if got := stored(want.key)[want.member]; !settingSameJSON(t, got, want.value) {
			t.Errorf("%s.%s = %v, want %v", want.key, want.member, got, want.value)
		}
	}
	r.afterPlan = nil
	if len(r.changes(t, after)) == 0 {
		t.Error("the next plan does not show the edits")
	}
	r.apply(t, after)
	r.requireNoChanges(t, after)
}

// Taking a section over keeps the switches that the configuration leaves out.
func TestSettingAdoptKeepsUnconfiguredSwitches(t *testing.T) {
	for section, tc := range map[string]struct {
		key    string
		stored map[string]any
		config map[string]any
	}{
		"syslog": {
			"rsyslogd",
			map[string]any{"enabled": true, "debug": true, "netconsole_enabled": true},
			map[string]any{"ip": "10.0.0.5"},
		},
		"auto_speedtest": {"auto_speedtest", map[string]any{"enabled": true}, map[string]any{"cron_expr": "0 3 * * *"}},
		"dpi":            {"dpi", map[string]any{"fingerprintingEnabled": true}, map[string]any{"enabled": true}},
		"lcm": {
			"lcm",
			map[string]any{"enabled": false, "sync": false, "touch_event": false},
			map[string]any{"brightness": 50},
		},
	} {
		t.Run(section, func(t *testing.T) {
			col := settingCollection(settingDoc(tc.key, tc.stored))
			r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
			config := map[string]any{section: tc.config}
			r.apply(t, config)
			r.requireNoChanges(t, config)
			for member, want := range tc.stored {
				if got := col.docs[0][member]; got != want {
					t.Errorf("%s = %v after the section was taken over, want %v", member, got, want)
				}
			}
		})
	}
}

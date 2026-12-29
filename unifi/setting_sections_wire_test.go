package unifi

import "testing"

func settingSectionsCollection() *wireCollection {
	return settingCollection(
		settingDoc("locale", map[string]any{"timezone": "Etc/UTC"}),
		settingDoc("country", map[string]any{"code": 840}),
		merged(settingDoc("igmp_snooping", map[string]any{"querier_mode": "OFF"}), map[string]any{"_id": "igmp-doc"}),
		merged(settingDoc("ntp", nil), map[string]any{"_id": "ntp-doc"}),
	)
}

// One apply writes every configured section, changed or not.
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

// A removed section stays in the plan and is written again with what state
// holds, unless the section attribute is not computed, as igmp_snooping is.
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

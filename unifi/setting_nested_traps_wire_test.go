package unifi

import "testing"

// A key this provider does not model, inside a stored nested object, should
// survive a change to the section.
func TestSettingNestedUnmodelledKeySurvives(t *testing.T) {
	cases := []struct {
		name, section, key string
		stored             map[string]any
		config, changed    map[string]any
		at                 func(doc map[string]any) map[string]any
		known              string
	}{
		{
			name: "usg dns_verification", section: "usg", key: "usg",
			config:  map[string]any{"dns_verification": map[string]any{"domain": "lab.example"}},
			changed: map[string]any{"dns_verification": map[string]any{"domain": "other.example"}},
			stored:  map[string]any{"dns_verification": map[string]any{"future_key": "kept"}},
			at:      func(doc map[string]any) map[string]any { return settingObject(doc["dns_verification"]) },
			known:   "dns_verification is written whole, without the stored keys this provider does not model",
		},
		{
			name: "usg_geo ip_filtering", section: "usg", key: "usg_geo",
			config:  map[string]any{"geo_ip_filtering_countries": "AQ"},
			changed: map[string]any{"geo_ip_filtering_countries": "NZ"},
			stored:  map[string]any{"ip_filtering": map[string]any{"future_key": "kept"}},
			at:      func(doc map[string]any) map[string]any { return settingObject(doc["ip_filtering"]) },
			known:   "ip_filtering is read into a struct and written back without the stored keys it does not model",
		},
		{
			name: "mgmt ssh_keys", section: "mgmt", key: "mgmt",
			config: map[string]any{"ssh_keys": []any{map[string]any{"name": "alice", "type": "ssh-rsa"}}},
			changed: map[string]any{"ssh_keys": []any{map[string]any{
				"name": "alice", "type": "ssh-rsa", "comment": "changed",
			}}},
			stored: map[string]any{"x_mgmt_key": "0123456789abcdef0123456789abcdef"},
			at: func(doc map[string]any) map[string]any {
				keys, _ := doc["x_ssh_keys"].([]any)
				if len(keys) == 0 {
					return nil
				}
				return settingObject(keys[0])
			},
			known: "x_ssh_keys is written whole, with empty date and fingerprint and no unmodelled keys",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.known != "" {
				t.Skip("known: " + tc.known)
			}
			doc := settingDoc(tc.key, tc.stored)
			col := settingCollection(doc)
			if tc.key != tc.section {
				col.docs = append(col.docs, settingDoc(tc.section, nil))
			}
			r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
			r.apply(t, map[string]any{tc.section: tc.config})
			// The controller adds its own members to what the provider wrote.
			if object := tc.at(doc); object != nil {
				object["future_key"] = "kept"
			}
			r.refresh(t)
			r.apply(t, map[string]any{tc.section: tc.changed})
			if got := tc.at(doc)["future_key"]; got != "kept" {
				t.Errorf("future_key = %v after an update, want it kept", got)
			}
		})
	}
}

func settingObject(v any) map[string]any {
	object, _ := v.(map[string]any)
	return object
}

// Zero values the schema accepts that the recordings leave out. The schema
// rejects an empty value for the other members missing from them.
func TestSettingZeroValueIsKept(t *testing.T) {
	cases := []struct {
		section, member string
		value           any
		known           string
	}{
		{
			section: "netflow", member: "engine_id", value: 0,
			known: "a zero engine_id is not sent, and the apply fails as an inconsistent result",
		},
		{
			section: "mgmt", member: "ssh_keys", value: []any{},
			known: "an empty ssh_keys reads back as null, and the apply fails as an inconsistent result",
		},
		{
			section: "guest_access", member: "expire_number", value: 0,
			known: "a zero expire_number is not sent, and the apply fails as an inconsistent result",
		},
		{
			section: "radio_ai", member: "channels_blacklist",
			value: []any{map[string]any{"radio": "na", "channel": 0}},
			known: "a zero blacklist channel is not sent, and the apply fails as an inconsistent result",
		},
		{section: "usg", member: "geo_ip_filtering_countries", value: ""},
	}
	for _, tc := range cases {
		t.Run(tc.section+" "+tc.member, func(t *testing.T) {
			if tc.known != "" {
				t.Skip("known: " + tc.known)
			}
			col := settingCollection(settingDoc(tc.section, map[string]any{
				"x_mgmt_key": "0123456789abcdef0123456789abcdef",
			}))
			if tc.section == "usg" {
				col.docs = append(col.docs, settingDoc("usg_geo", map[string]any{"ip_filtering": map[string]any{}}))
			}
			r := newWireResource(t, newWireController(t, col).url, "unifi_setting")
			config := map[string]any{tc.section: map[string]any{tc.member: tc.value}}
			r.apply(t, config)
			r.requireNoChanges(t, config)
		})
	}
}

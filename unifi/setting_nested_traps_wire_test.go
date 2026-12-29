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
	}{
		{
			name: "usg dns_verification", section: "usg", key: "usg",
			config:  map[string]any{"dns_verification": map[string]any{"domain": "lab.example"}},
			changed: map[string]any{"dns_verification": map[string]any{"domain": "other.example"}},
			stored:  map[string]any{"dns_verification": map[string]any{"future_key": "kept"}},
			at:      func(doc map[string]any) map[string]any { return settingObject(doc["dns_verification"]) },
		},
		{
			name: "usg_geo ip_filtering", section: "usg", key: "usg_geo",
			config:  map[string]any{"geo_ip_filtering_countries": "AQ"},
			changed: map[string]any{"geo_ip_filtering_countries": "NZ"},
			stored:  map[string]any{"ip_filtering": map[string]any{"future_key": "kept"}},
			at:      func(doc map[string]any) map[string]any { return settingObject(doc["ip_filtering"]) },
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
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
	}{
		{
			section: "netflow", member: "engine_id", value: 0,
		},
		{
			section: "mgmt", member: "ssh_keys", value: []any{},
		},
		{
			section: "guest_access", member: "expire_number", value: 0,
		},
		{
			section: "radio_ai", member: "channels_blacklist",
			value: []any{map[string]any{"radio": "na", "channel": 0}},
		},
		{section: "usg", member: "geo_ip_filtering_countries", value: ""},
	}
	for _, tc := range cases {
		t.Run(tc.section+" "+tc.member, func(t *testing.T) {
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

// The controller dates and fingerprints a key it stores; neither is in the
// schema, and a later write must send both back.
func TestSettingMgmtSSHKeyKeepsItsDateAndFingerprint(t *testing.T) {
	doc := settingDoc("mgmt", map[string]any{"x_mgmt_key": "0123456789abcdef0123456789abcdef"})
	r := newWireResource(t, newWireController(t, settingCollection(doc)).url, "unifi_setting")
	config := func(comment string) map[string]any {
		return map[string]any{"mgmt": map[string]any{"ssh_keys": []any{
			map[string]any{"name": "alice", "type": "ssh-rsa", "comment": comment},
		}}}
	}
	stored := func() map[string]any {
		keys, _ := doc["x_ssh_keys"].([]any)
		return settingObject(keys[0])
	}
	r.apply(t, config("first"))
	stored()["date"], stored()["fingerprint"] = "2026-01-02T03:04:05Z", "aa:bb"
	r.apply(t, config("second"))
	if got := stored(); got["date"] != "2026-01-02T03:04:05Z" || got["fingerprint"] != "aa:bb" {
		t.Errorf("stored key = %v, want its date and fingerprint kept", got)
	}
}

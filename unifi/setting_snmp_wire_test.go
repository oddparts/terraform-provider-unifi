package unifi

import "testing"

func TestSettingSnmpWire(t *testing.T) {
	col := settingCollection(settingDoc("snmp", map[string]any{"enabledV3": false}))
	all := map[string]any{
		"community": "lab-community", "enabled": true, "enabled_v3": true,
		"password": "snmp-password", "username": "monitor",
	}
	requireSettingWire(t, "snmp", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", all},
		{"rotate the secrets", merged(all, map[string]any{
			"community": "another-community", "password": "another-password",
		})},
		// The strings reject an empty value.
		{"every zero value", map[string]any{"enabled": false, "enabled_v3": false}},
	})
}

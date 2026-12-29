package unifi

import "testing"

func TestSettingRadiusWire(t *testing.T) {
	col := settingCollection(settingDoc("radius", map[string]any{"auth_port": 1812}))
	requireSettingWire(t, "radius", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", map[string]any{
			"accounting_enabled": true, "acct_port": 1813, "auth_port": 1812, "enabled": true,
			"interim_update_interval": "1h0m0s", "secret": "radius-secret",
		}},
		{"rotate the secret", map[string]any{
			"accounting_enabled": true, "acct_port": 1813, "auth_port": 1812, "enabled": true,
			"interim_update_interval": "1h0m0s", "secret": "another-secret",
		}},
		// The ports and secret reject a zero.
		{"every zero value", map[string]any{
			"accounting_enabled": false, "enabled": false, "interim_update_interval": "0s",
		}},
	})
}

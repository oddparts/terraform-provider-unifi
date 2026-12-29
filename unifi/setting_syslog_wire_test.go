package unifi

import "testing"

func TestSettingSyslogWire(t *testing.T) {
	col := settingCollection(settingDoc("rsyslogd", map[string]any{"netconsole_host": "stored.example"}))
	requireSettingWire(t, "syslog", col, []wireStep{
		{"adopt the section with one member", map[string]any{"debug": true}},
		{"change it", map[string]any{"debug": false}},
		{"set every member", map[string]any{
			"contents": []any{"device", "client"}, "debug": true, "enabled": true, "ip": "10.0.0.5",
			"log_all_contents": true, "netconsole_enabled": true, "netconsole_host": "10.0.0.6",
			"netconsole_port": 1514, "port": 514, "this_controller": true, "this_controller_encrypted_only": true,
		}},
		// The ports reject zero.
		{"every zero value and empty list", map[string]any{
			"contents": []any{}, "debug": false, "enabled": false, "ip": "", "log_all_contents": false,
			"netconsole_enabled": false, "netconsole_host": "", "this_controller": false,
			"this_controller_encrypted_only": false,
		}},
	})
}

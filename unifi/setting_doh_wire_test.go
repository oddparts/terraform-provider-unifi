package unifi

import "testing"

func TestSettingDohWire(t *testing.T) {
	col := settingCollection(settingDoc("doh", map[string]any{"state": "off"}))
	server := func(name, stamp string) map[string]any {
		return map[string]any{"server_name": name, "sdns_stamp": stamp}
	}
	first := server("first.example", "sdns://first")
	second := merged(server("second.example", "sdns://second"), map[string]any{"enabled": false})
	custom := func(servers ...any) map[string]any {
		return map[string]any{
			"state": "custom", "server_names": []any{"cloudflare"},
			"custom_servers": append([]any{}, servers...),
		}
	}
	requireSettingWire(t, "doh", col, []wireStep{
		{"adopt the section with one member", map[string]any{"state": "auto"}},
		{"change it", map[string]any{"state": "manual"}},
		{"set every member", custom(first)},
		{"add a custom server", custom(first, second)},
		{"change a custom server", custom(merged(first, map[string]any{"enabled": false}), second)},
		{"remove a custom server", custom(second)},
		{"empty strings", custom(server("", ""))},
		// state rejects an empty string.
		{"empty the lists", map[string]any{"state": "off", "server_names": []any{}, "custom_servers": []any{}}},
	})
}

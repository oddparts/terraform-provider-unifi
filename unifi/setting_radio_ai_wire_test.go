package unifi

import "testing"

func TestSettingRadioAiWire(t *testing.T) {
	col := settingCollection(settingDoc("radio_ai", map[string]any{"cron_expr": "0 3 * * *"}))
	blacklist := func(radio string, channel, width int) map[string]any {
		return map[string]any{"radio": radio, "channel": channel, "channel_width": width}
	}
	radio := func(name string, width int, dfs bool) map[string]any {
		return map[string]any{"radio": name, "channel_width": width, "dfs": dfs}
	}
	all := map[string]any{
		"auto_adjust_channels_to_country": true, "auto_channel_presets_type": "custom",
		"channels_6e": []any{5, 21}, "channels_blacklist": []any{blacklist("na", 36, 40)},
		"channels_na": []any{36, 40}, "channels_ng": []any{1, 6, 11}, "cron_expr": "30 4 * * 1",
		"enabled": true, "exclude_devices": []any{"aa:bb:cc:dd:ee:01"},
		"high_priority_devices": []any{"aa:bb:cc:dd:ee:02"}, "ht_modes_na": []any{40, 80},
		"ht_modes_ng": []any{20}, "optimize": []any{"channel", "power"}, "radios": []any{"na", "ng"},
		"radios_configuration": []any{radio("na", 80, true)}, "setting_preference": "manual",
	}
	lists := func(black, radios []any) map[string]any {
		return merged(all, map[string]any{"channels_blacklist": black, "radios_configuration": radios})
	}
	requireSettingWire(t, "radio_ai", col, []wireStep{
		{"adopt the section with one member", map[string]any{"enabled": true}},
		{"change it", map[string]any{"enabled": false}},
		{"set every member", all},
		{"add to each nested list", lists(
			[]any{blacklist("na", 36, 40), blacklist("ng", 11, 20)},
			[]any{radio("na", 80, true), radio("ng", 20, false)},
		)},
		{"change an element of each nested list", lists(
			[]any{blacklist("na", 44, 80), blacklist("ng", 11, 20)},
			[]any{radio("na", 160, false), radio("ng", 20, false)},
		)},
		{"remove from each nested list", lists(
			[]any{blacklist("ng", 11, 20)}, []any{radio("ng", 20, false)},
		)},
		{"zero values inside the nested lists", lists(
			[]any{map[string]any{"radio": "ng"}}, []any{map[string]any{"radio": "ng", "dfs": false}},
		)},
		// The presets type and setting_preference reject an empty string.
		{"every zero value and empty list", map[string]any{
			"auto_adjust_channels_to_country": false, "channels_6e": []any{}, "channels_blacklist": []any{},
			"channels_na": []any{}, "channels_ng": []any{}, "cron_expr": "", "enabled": false,
			"exclude_devices": []any{}, "high_priority_devices": []any{}, "ht_modes_na": []any{},
			"ht_modes_ng": []any{}, "optimize": []any{}, "radios": []any{}, "radios_configuration": []any{},
		}},
	})
}

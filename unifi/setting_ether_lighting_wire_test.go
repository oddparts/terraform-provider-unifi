package unifi

import "testing"

func TestSettingEtherLightingWire(t *testing.T) {
	col := settingCollection(settingDoc("ether_lighting", nil))
	override := func(key, colour string) map[string]any {
		return map[string]any{"key": key, "raw_color_hex": colour}
	}
	both := func(networks, speeds []any) map[string]any {
		return map[string]any{"network_overrides": networks, "speed_overrides": speeds}
	}
	requireSettingWire(t, "ether_lighting", col, []wireStep{
		{"adopt the section with one override", map[string]any{
			"network_overrides": []any{override("net-lan", "ff0000")},
		}},
		{"add speed overrides", both(
			[]any{override("net-lan", "ff0000")}, []any{override("GbE", "00ff00")},
		)},
		{"add an element to each list", both(
			[]any{override("net-lan", "ff0000"), override("net-iot", "0000ff")},
			[]any{override("GbE", "00ff00"), override("FE", "ffff00")},
		)},
		{"change an element of each list", both(
			[]any{override("net-lan", "ff8800"), override("net-iot", "0000ff")},
			[]any{override("GbE", "00ff88"), override("FE", "ffff00")},
		)},
		{"remove an element of each list", both(
			[]any{override("net-iot", "0000ff")}, []any{override("FE", "ffff00")},
		)},
		// raw_color_hex and the network key reject an empty string.
		{"a zero colour", both([]any{override("net-lan", "000000")}, []any{override("GbE", "000000")})},
		{"empty both lists", both([]any{}, []any{})},
	})
}

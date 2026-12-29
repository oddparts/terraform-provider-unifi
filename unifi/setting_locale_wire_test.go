package unifi

import "testing"

func TestSettingLocaleWire(t *testing.T) {
	col := settingCollection(settingDoc("locale", map[string]any{"timezone": "Etc/UTC"}))
	requireSettingWire(t, "locale", col, []wireStep{
		{"adopt the section", map[string]any{"timezone": "Pacific/Auckland"}},
		{"change it", map[string]any{"timezone": "Europe/London"}},
		{"every zero value", map[string]any{"timezone": ""}},
	})
}

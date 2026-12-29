package unifi

import "testing"

func TestSettingCountryWire(t *testing.T) {
	col := settingCollection(settingDoc("country", map[string]any{"code": 840}))
	requireSettingWire(t, "country", col, []wireStep{
		{"adopt the section", map[string]any{"code": 554}},
		{"change the code", map[string]any{"code": 36}},
		{"every zero value", map[string]any{"code": 0}},
	})
}

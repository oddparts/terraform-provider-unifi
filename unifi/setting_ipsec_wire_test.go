package unifi

import "testing"

func TestSettingIpsecWire(t *testing.T) {
	col := settingCollection(settingDoc("ipsec", map[string]any{"ikev2_reauthentication_method": "break-before-make"}))
	requireSettingWire(t, "ipsec", col, []wireStep{
		{"adopt the section", map[string]any{"ikev2_reauthentication_method": "make-before-break"}},
		{"change it", map[string]any{"ikev2_reauthentication_method": "break-before-make"}},
		{"every zero value", map[string]any{"ikev2_reauthentication_method": ""}},
	})
}

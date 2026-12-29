package unifi

import "testing"

func TestSettingTrafficFlowWire(t *testing.T) {
	col := settingCollection(settingDoc("traffic_flow", map[string]any{"unifi_services_enabled": true}))
	all := func(on bool) map[string]any {
		return map[string]any{
			"enabled_allowed_traffic": on, "gateway_dns_enabled": on,
			"unifi_device_management_enabled": on, "unifi_services_enabled": on,
		}
	}
	requireSettingWire(t, "traffic_flow", col, []wireStep{
		{"adopt the section with one member", map[string]any{"gateway_dns_enabled": true}},
		{"change it", map[string]any{"gateway_dns_enabled": false}},
		{"set every member", all(true)},
		{"every zero value", all(false)},
	})
}

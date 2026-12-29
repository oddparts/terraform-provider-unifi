package unifi

import "testing"

func TestSettingMdnsWire(t *testing.T) {
	col := settingCollection(settingDoc("mdns", map[string]any{"mode": "auto"}))
	service := func(name, address string) map[string]any {
		return map[string]any{"name": name, "address": address}
	}
	code := func(c string) map[string]any { return map[string]any{"code": c} }
	custom := func(services, predefined []any) map[string]any {
		return map[string]any{"mode": "custom", "custom_services": services, "predefined_services": predefined}
	}
	printer := service("printer", "_ipp._tcp.local")
	web := service("web", "_http._tcp.local")
	requireSettingWire(t, "mdns", col, []wireStep{
		{"adopt the section with one member", map[string]any{"mode": "all"}},
		{"change it", map[string]any{"mode": "auto"}},
		{"set every member", custom([]any{printer}, []any{code("printers")})},
		{"add to each list", custom([]any{printer, web}, []any{code("printers"), code("sonos")})},
		{"change an element of each list", custom(
			[]any{service("printer", "_ipps._tcp.local"), web}, []any{code("scanners"), code("sonos")},
		)},
		{"remove from each list", custom([]any{web}, []any{code("sonos")})},
		// The service name, address and code reject an empty string.
		{"empty both lists", custom([]any{}, []any{})},
	})
}

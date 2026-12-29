package unifi

import "testing"

func dnsRecordCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/static-dns"}
}

func TestDNSRecordWire(t *testing.T) {
	c := newWireController(t, dnsRecordCollection())
	r := newWireResource(t, c.url, "unifi_dns_record")
	base := map[string]any{"name": "host.example", "record_type": "A", "value": "10.0.0.1"}
	with := func(extra map[string]any) map[string]any { return merged(base, extra) }
	requireWire(t, "dns_record", c, r, []wireStep{
		{"create with only the required attributes", base},
		{"change one attribute", with(map[string]any{"value": "10.0.0.2"})},
		{"set every optional attribute", with(map[string]any{
			"value": "10.0.0.2", "enabled": false, "port": 443, "priority": 10, "ttl": "5m0s", "weight": 5,
		})},
	})
}

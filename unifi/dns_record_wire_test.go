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

// Removing an optional attribute removes it from the stored record. The
// endpoint replaces the whole object, so the key can go.
func TestDNSRecordRemovedAttributeIsCleared(t *testing.T) {
	col := dnsRecordCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_dns_record")
	base := map[string]any{"name": "host.example", "record_type": "A", "value": "10.0.0.1"}
	r.apply(t, merged(base, map[string]any{"port": 443, "ttl": "5m0s"}))
	r.apply(t, base)
	for _, wire := range []string{"port", "ttl"} {
		if got, ok := col.docs[0][wire]; ok {
			t.Errorf("the controller still stores %s = %v", wire, got)
		}
	}
	r.requireAttr(t, "port", nil)
	r.requireNoChanges(t, base)
}

// A key this provider does not model survives an update.
func TestDNSRecordUnmodelledKeySurvives(t *testing.T) {
	col := dnsRecordCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_dns_record")
	base := map[string]any{"name": "host.example", "record_type": "A", "value": "10.0.0.1"}
	r.apply(t, base)
	col.docs[0]["future_key"] = "kept"
	r.apply(t, merged(base, map[string]any{"value": "10.0.0.2"}))
	if got := col.docs[0]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

// Drift made on the controller reaches the plan.
func TestDNSRecordDriftIsSeen(t *testing.T) {
	col := dnsRecordCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_dns_record")
	base := map[string]any{"name": "host.example", "record_type": "A", "value": "10.0.0.1"}
	r.apply(t, base)
	col.docs[0]["port"] = 80
	if changes := r.changes(t, base); len(changes) != 1 {
		t.Errorf("a port set on the controller plans %v, want its removal alone", changes)
	}
}

package unifi

import (
	"strings"
	"testing"
)

// When an answer lacks a value and reading it again fails, the write counts as
// not verified, not as refused.
func TestUnverifiedWriteIsNotCalledRefused(t *testing.T) {
	col := restCollection("default", "firewallgroup")
	col.answer = func(doc map[string]any) { delete(doc, "name") }
	r := newWireResource(t, newWireController(t, col).url, "unifi_firewall_group")
	for _, name := range []string{"created", "updated"} {
		config := map[string]any{"name": name, "type": "address-group", "members": []any{"10.0.0.1"}}
		col.unreadable = false
		r.afterPlan = func() { col.unreadable = true }
		diags, inconsistent := r.tryApply(t, r.config(t, config))
		requireNoProtoErrors(t, "ApplyResourceChange", diags)
		if len(inconsistent) != 0 {
			t.Errorf("inconsistent result after apply: %v", inconsistent)
		}
		if text := protoWarningText(diags); !strings.Contains(text, "Not Verified") || !strings.Contains(text, "name") {
			t.Errorf("%s: the apply says %q, want name as not verified", name, text)
		}
		r.requireAttr(t, "name", name)
	}
}

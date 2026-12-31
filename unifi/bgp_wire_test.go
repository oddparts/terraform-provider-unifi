package unifi

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// bgpWireCollection stores, beside each write, what the controller reports
// about a configuration and a key the provider does not model.
func bgpWireCollection() *wireCollection {
	return &wireCollection{
		path:      "/v2/api/site/default/bgp/config",
		singleton: true,
		store: func(body map[string]any) {
			body["device_mac"] = "aa:bb:cc:00:00:01"
			body["error"] = false
			body["redistribute_to_sd_wan"] = true
			body["redistribute_to_sd_wan_type"] = "connected"
			body["future_key"] = "kept"
		},
	}
}

func bgpWirePeer(name string, extra map[string]any) map[string]any {
	return merged(map[string]any{"name": name, "remote_as": 64601}, extra)
}

func bgpWireStructured(peers ...any) map[string]any {
	return map[string]any{"asn": 64600, "router_id": "10.0.0.1", "peers": append([]any{}, peers...)}
}

func TestBGPWire(t *testing.T) {
	c := newWireController(t, bgpWireCollection())
	r := newWireResource(t, c.url, "unifi_bgp")
	raw := map[string]any{"config": "router bgp 64500\n"}
	with := func(extra map[string]any) map[string]any { return merged(raw, extra) }
	requireWire(t, "bgp", c, r, []wireStep{
		{"create with nothing configured", map[string]any{}},
		{"change one attribute", map[string]any{"enabled": true}},
		{"set every optional attribute of a raw configuration", with(map[string]any{
			"enabled": true, "description": "lab bgp", "upload_file_name": "lab.conf",
		})},
		{"false and empty strings", map[string]any{
			"config": "", "enabled": false, "description": "",
		}},
	})
}

// The controller refuses a configuration whose file has no name.
func TestBGPFileNameIsNotEmpty(t *testing.T) {
	r := newWireResource(t, newWireController(t, bgpWireCollection()).url, "unifi_bgp")
	if found := validationErrors(t, r, map[string]any{"upload_file_name": ""}); !slices.Equal(found, []string{"upload_file_name"}) {
		t.Errorf("errors at %q, want upload_file_name", found)
	}
}

func TestBGPStructuredWire(t *testing.T) {
	c := newWireController(t, bgpWireCollection())
	r := newWireResource(t, c.url, "unifi_bgp")
	full := bgpWirePeer("spine", map[string]any{
		"description": "spine one", "networks": []any{"10.1.0.0/24", "10.2.0.0/24"},
	})
	second := bgpWirePeer("leaf", map[string]any{"remote_as": 64602})
	moved := merged(bgpWireStructured(full, second), map[string]any{"router_id": "10.0.0.2"})
	requireWire(t, "bgp_structured", c, r, []wireStep{
		{"create with asn, router_id and one bare peer", bgpWireStructured(bgpWirePeer("spine", nil))},
		{"change the router id", merged(bgpWireStructured(bgpWirePeer("spine", nil)), map[string]any{"router_id": "10.0.0.2"})},
		{"add a peer and set every peer attribute", moved},
		{"change an unrelated attribute", merged(moved, map[string]any{"enabled": true})},
		{"empty a peer's networks and description", merged(moved, map[string]any{
			"enabled": true,
			"peers":   []any{bgpWirePeer("spine", map[string]any{"description": "", "networks": []any{}}), second},
		})},
		{"remove a peer", merged(moved, map[string]any{"enabled": true, "peers": []any{second}})},
		{"no peers", merged(moved, map[string]any{"enabled": true, "peers": []any{}})},
	})
}

func TestBGPCreateRefusesAnExistingConfiguration(t *testing.T) {
	col := bgpWireCollection()
	col.docs = []map[string]any{{"_id": "aaaaaaaaaaaaaaaaaaaaaaa1", "enabled": false, "frr_bgpd_config": "router bgp 1\n"}}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_bgp")
	diags, _ := r.tryApply(t, r.config(t, bgpWireStructured(bgpWirePeer("spine", nil))))
	requireDiagnostic(t, diags, "terraform import <address> default:aaaaaaaaaaaaaaaaaaaaaaa1")
	requireNoWrites(t, c)
}

// The create is retried while the controller answers not-found, four times in all.
func TestBGPCreateRetriesNotFound(t *testing.T) {
	for missing, fails := range map[int]bool{3: false, 4: true} {
		col := bgpWireCollection()
		col.missing = missing
		c := newWireController(t, col)
		r := newWireResource(t, c.url, "unifi_bgp")
		diags, _ := r.tryApply(t, r.config(t, map[string]any{"enabled": true}))
		if got := protoErrorText(diags) != ""; got != fails {
			t.Errorf("%d refusals: failed = %v, want %v", missing, got, fails)
		}
		if got := len(c.takeWrites()); got != 4 {
			t.Errorf("%d refusals: %d POSTs, want 4", missing, got)
		}
	}
}

func bgpWireStored(t *testing.T, config map[string]any) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := bgpWireCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_bgp")
	r.apply(t, config)
	c.takeWrites()
	return col, c, r
}

func TestBGPImportPlansNothing(t *testing.T) {
	config := map[string]any{"config": "router bgp 64500\n", "enabled": true}
	_, c, _ := bgpWireStored(t, config)
	r := newWireResource(t, c.url, "unifi_bgp")
	r.importID(t, "000000000000000000000001")
	r.requireNoChanges(t, config)
}

// A site has one configuration, so an id says only whether it is the right site.
func TestBGPImportRefusesAnotherID(t *testing.T) {
	_, c, r := bgpWireStored(t, map[string]any{"enabled": true})
	for id, wanted := range map[string]bool{
		"aaaaaaaaaaaaaaaaaaaaaaa9": false, "default:aaaaaaaaaaaaaaaaaaaaaaa9": false, "default:000000000000000000000001": true,
	} {
		resp, err := r.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{TypeName: r.typeName, ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if !wanted {
			requireDiagnostic(t, resp.Diagnostics, `site "default" has the ID 000000000000000000000001`)
		} else {
			requireNoProtoErrors(t, "ImportResourceState", resp.Diagnostics)
		}
	}
	requireNoWrites(t, c)
}

// The structured attributes are not read back, so an import is one update away
// from an empty plan.
func TestBGPImportThenStructured(t *testing.T) {
	config := bgpWireStructured(bgpWirePeer("spine", nil))
	_, c, _ := bgpWireStored(t, config)
	r := newWireResource(t, c.url, "unifi_bgp")
	r.importID(t, "000000000000000000000001")
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestBGPRemovedDescriptionStays(t *testing.T) {
	_, _, r := bgpWireStored(t, map[string]any{"description": "lab bgp"})
	r.apply(t, map[string]any{})
	r.requireAttr(t, "description", "lab bgp")
	r.requireNoChanges(t, map[string]any{})
}

// Moving from asn, router_id and peers to a written configuration must send
// that configuration.
func TestBGPStructuredToRawConfig(t *testing.T) {
	col, _, r := bgpWireStored(t, bgpWireStructured(bgpWirePeer("spine", nil)))
	config := map[string]any{"config": "router bgp 64500\n"}
	diags, inconsistent := r.tryApply(t, r.config(t, config))
	requireNoProtoErrors(t, "ApplyResourceChange", diags)
	for _, problem := range inconsistent {
		t.Errorf("inconsistent result after apply: %s", problem)
	}
	if got := col.docs[0]["frr_bgpd_config"]; got != "router bgp 64500\n" {
		t.Errorf("the controller holds %q, want the written configuration", got)
	}
	r.requireNoChanges(t, config)
}

func TestBGPDroppedValueIsSeen(t *testing.T) {
	col, _, r := bgpWireStored(t, map[string]any{"enabled": false})
	col.store = func(body map[string]any) { body["enabled"] = false }
	config := map[string]any{"enabled": true}
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("an enabled the controller dropped plans nothing")
	}
}

func TestBGPUnreportedValues(t *testing.T) {
	col, _, r := bgpWireStored(t, map[string]any{"description": "lab bgp"})
	col.answer = func(doc map[string]any) {
		delete(doc, "device_mac")
		delete(doc, "redistribute_to_sd_wan_type")
	}
	r.requireNoChanges(t, map[string]any{"description": "lab bgp"})
}

func TestBGPUnmodelledKeySurvives(t *testing.T) {
	col, _, r := bgpWireStored(t, map[string]any{"enabled": false})
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, map[string]any{"enabled": true})
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestBGPDriftIsSeen(t *testing.T) {
	col, _, r := bgpWireStored(t, map[string]any{"config": "router bgp 64500\n"})
	col.docs[0]["frr_bgpd_config"] = "router bgp 1\n"
	changes := r.changes(t, map[string]any{"config": "router bgp 64500\n"})
	if text := strings.Join(changes, " "); !strings.Contains(text, "config") {
		t.Errorf("a configuration changed on the controller plans %q", text)
	}
}

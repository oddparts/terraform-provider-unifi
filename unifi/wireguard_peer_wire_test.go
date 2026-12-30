package unifi

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// wireguardPeerCollection stores, beside each write, what the controller
// assigns a peer and a key the provider does not model.
func wireguardPeerCollection() *wireCollection {
	return &wireCollection{
		path:  "/v2/api/site/default/wireguard/net1/users",
		batch: true,
		store: func(body map[string]any) {
			body["network_id"] = "net1"
			body["legacy_id"] = "legacy1"
			body["interface_ipv6"] = "fd00::2"
			body["future_key"] = "kept"
		},
	}
}

const (
	wireguardPeerPublicKey  = "aGVsbG8taGVsbG8taGVsbG8taGVsbG8taGVsbG8tMDE="
	wireguardPeerPublicKey2 = "aGVsbG8taGVsbG8taGVsbG8taGVsbG8taGVsbG8tMDI="
	wireguardPeerPSK        = "cHNrLXBzay1wc2stcHNrLXBzay1wc2stcHNrLXBzazE="
	wireguardPeerID         = "000000000000000000000001"
)

func wireguardPeerBase() map[string]any {
	return map[string]any{
		"name": "laptop", "network_id": "net1", "interface_ip": "10.6.0.2", "public_key": wireguardPeerPublicKey,
	}
}

func TestWireguardPeerWire(t *testing.T) {
	c := newWireController(t, wireguardPeerCollection())
	r := newWireResource(t, c.url, "unifi_wireguard_peer")
	with := func(extra map[string]any) map[string]any { return merged(wireguardPeerBase(), extra) }
	full := map[string]any{"allowed_ips": []any{"10.20.0.0/24", "10.21.0.0/24"}, "preshared_key": wireguardPeerPSK}
	requireWire(t, "wireguard_peer", c, r, []wireStep{
		{"create with only the required attributes", wireguardPeerBase()},
		{"change one attribute", with(map[string]any{"name": "desktop"})},
		{"set every optional attribute", with(full)},
		{"change the address and public key", with(merged(full, map[string]any{
			"interface_ip": "10.6.0.3", "public_key": wireguardPeerPublicKey2,
		}))},
		{"remove one allowed network", with(merged(full, map[string]any{"allowed_ips": []any{"10.20.0.0/24"}}))},
		{"empty the list and the pre-shared key", with(map[string]any{"allowed_ips": []any{}, "preshared_key": ""})},
	})
}

func TestWireguardPeerCreateWithEverythingWire(t *testing.T) {
	c := newWireController(t, wireguardPeerCollection())
	r := newWireResource(t, c.url, "unifi_wireguard_peer")
	requireWire(t, "wireguard_peer_create", c, r, []wireStep{
		{"create with every attribute", merged(wireguardPeerBase(), map[string]any{
			"allowed_ips": []any{"10.20.0.0/24"}, "preshared_key": wireguardPeerPSK,
		})},
	})
}

func wireguardPeerStored(t *testing.T) (*wireCollection, *wireController, *wireResource, map[string]any) {
	t.Helper()
	col := wireguardPeerCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wireguard_peer")
	config := merged(wireguardPeerBase(), map[string]any{"preshared_key": wireguardPeerPSK})
	r.apply(t, config)
	c.takeWrites()
	return col, c, r, config
}

func TestWireguardPeerImportPlansNothing(t *testing.T) {
	for _, handle := range []string{"net1:" + wireguardPeerID, "default:net1:" + wireguardPeerID} {
		t.Run(handle, func(t *testing.T) {
			_, c, _, config := wireguardPeerStored(t)
			r := newWireResource(t, c.url, "unifi_wireguard_peer")
			r.importID(t, handle)
			r.requireAttr(t, "preshared_key", wireguardPeerPSK)
			r.requireNoChanges(t, config)
		})
	}
}

// Identities held only the id before, and a refresh fills in the rest.
func TestWireguardPeerRefreshCompletesTheIdentity(t *testing.T) {
	_, _, r, _ := wireguardPeerStored(t)
	upgraded, err := r.server.UpgradeResourceIdentity(context.Background(), &tfprotov6.UpgradeResourceIdentityRequest{
		TypeName: r.typeName, Version: 3, RawIdentity: &tfprotov6.RawState{JSON: []byte(`{"id":"` + wireguardPeerID + `"}`)},
	})
	if err != nil {
		t.Fatalf("UpgradeResourceIdentity: %v", err)
	}
	requireNoProtoErrors(t, "UpgradeResourceIdentity", upgraded.Diagnostics)
	want := r.identity
	r.identity = upgraded.UpgradedIdentity
	r.refresh(t)
	if !reflect.DeepEqual(r.identity, want) {
		t.Errorf("the refreshed identity is %+v, want %+v as the create gave", r.identity, want)
	}
}

func TestWireguardPeerRemovedOptionalsStay(t *testing.T) {
	_, _, r, _ := wireguardPeerStored(t)
	r.apply(t, wireguardPeerBase())
	r.requireAttr(t, "preshared_key", wireguardPeerPSK)
	r.requireNoChanges(t, wireguardPeerBase())
}

// A key the controller withholds stays in state and on the next write.
func TestWireguardPeerWithheldPresharedKeyIsKept(t *testing.T) {
	col, _, r, config := wireguardPeerStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "preshared_key") }
	r.requireNoChanges(t, config)
	r.requireAttr(t, "preshared_key", wireguardPeerPSK)
}

// An empty string is a cleared key, not a withheld one.
func TestWireguardPeerClearedPresharedKeyIsSeen(t *testing.T) {
	col, _, r, config := wireguardPeerStored(t)
	col.docs[0]["preshared_key"] = ""
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a key cleared on the controller plans nothing")
	}
	r.requireAttr(t, "preshared_key", "")
}

// A peer that never had a key reads an empty one as no key.
func TestWireguardPeerUnsetPresharedKeyReadsEmpty(t *testing.T) {
	col := wireguardPeerCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wireguard_peer")
	r.apply(t, wireguardPeerBase())
	col.docs[0]["preshared_key"] = ""
	r.requireNoChanges(t, wireguardPeerBase())
}

func TestWireguardPeerDroppedValueIsSeen(t *testing.T) {
	col, _, r, config := wireguardPeerStored(t)
	col.store = func(body map[string]any) { body["name"] = "laptop" }
	renamed := merged(config, map[string]any{"name": "desktop"})
	r.tryApply(t, r.config(t, renamed))
	if changes := r.changes(t, renamed); len(changes) == 0 {
		t.Error("a name the controller dropped plans nothing")
	}
}

func TestWireguardPeerUnmodelledKeySurvives(t *testing.T) {
	col, _, r, config := wireguardPeerStored(t)
	col.store = nil
	col.docs[0]["future_key"] = "mine"
	r.apply(t, merged(config, map[string]any{"name": "desktop"}))
	if got := col.docs[0]["future_key"]; got != "mine" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestWireguardPeerDriftIsSeen(t *testing.T) {
	col, _, r, config := wireguardPeerStored(t)
	col.docs[0]["interface_ip"] = "10.6.0.99"
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("an address changed on the controller plans nothing")
	}
}

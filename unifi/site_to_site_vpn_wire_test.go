package unifi

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
)

// The pre-shared keys are placeholders, not secrets.
func siteToSiteVPNCollection() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/networkconf", v1: true}
}

func siteToSiteVPNBase() map[string]any {
	return map[string]any{
		"name": "branch", "peer_ip": "203.0.113.9", "remote_subnets": []any{"10.20.0.0/24"},
	}
}

func siteToSiteVPNFull() map[string]any {
	return merged(siteToSiteVPNBase(), map[string]any{
		"enabled": true, "interface": "wan", "local_ip": "198.51.100.4", "key_exchange": "ikev2",
		"pre_shared_key": "placeholder-key-one", "profile": "customized",
		"remote_subnets": []any{"10.20.0.0/24", "10.21.0.0/24"},
		"ike_encryption": "aes256", "ike_hash": "sha256", "ike_dh_group": 14, "ike_lifetime": "8h0m0s",
		"esp_encryption": "aes128", "esp_hash": "sha1", "esp_dh_group": 5, "esp_lifetime": "1h0m0s",
		"pfs": true, "dynamic_routing": true, "route_distance": 30,
	})
}

func TestSiteToSiteVPNWire(t *testing.T) {
	c := newWireController(t, siteToSiteVPNCollection())
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	full := siteToSiteVPNFull()
	with := func(extra map[string]any) map[string]any { return merged(full, extra) }
	zeros := with(map[string]any{
		"enabled": false, "dynamic_routing": false, "pfs": false,
		"ike_lifetime": "30s", "esp_lifetime": "30s",
	})
	requireWire(t, "site_to_site_vpn", c, r, []wireStep{
		{"create with only the required attributes", siteToSiteVPNBase()},
		{"add a pre-shared key", merged(siteToSiteVPNBase(), map[string]any{"pre_shared_key": "placeholder-key-one"})},
		{"change one attribute", merged(siteToSiteVPNBase(), map[string]any{
			"name": "office", "pre_shared_key": "placeholder-key-one",
		})},
		{"set every optional attribute", full},
		{"rotate the pre-shared key", with(map[string]any{"pre_shared_key": "placeholder-key-two"})},
		{"change another attribute", with(map[string]any{
			"pre_shared_key": "placeholder-key-two", "peer_ip": "203.0.113.10",
		})},
		{"remove one remote subnet", with(map[string]any{"remote_subnets": []any{"10.21.0.0/24"}})},
		{"false values and the shortest lifetimes", zeros},
		{"no subnets with dynamic routing", with(map[string]any{"remote_subnets": []any{}})},
	})
}

func TestSiteToSiteVPNCreateWithEverythingWire(t *testing.T) {
	c := newWireController(t, siteToSiteVPNCollection())
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	requireWire(t, "site_to_site_vpn_create", c, r, []wireStep{
		{"create with every attribute", siteToSiteVPNFull()},
	})
}

func TestSiteToSiteVPNWriteOnlyKeyWire(t *testing.T) {
	c := newWireController(t, siteToSiteVPNCollection())
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	config := func(key string, version int, extra map[string]any) map[string]any {
		return merged(merged(siteToSiteVPNBase(), map[string]any{
			"pre_shared_key_wo": key, "pre_shared_key_wo_version": version,
		}), extra)
	}
	requireWire(t, "site_to_site_vpn_write_only", c, r, []wireStep{
		{"create with a write-only key", config("placeholder-key-one", 1, nil)},
		{"change another attribute", config("placeholder-key-one", 1, map[string]any{"name": "office"})},
		{"rotate the key", config("placeholder-key-two", 2, map[string]any{"name": "office"})},
	})
}

func siteToSiteVPNStored(t *testing.T) (*wireCollection, *wireController, *wireResource) {
	t.Helper()
	col := siteToSiteVPNCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	r.apply(t, siteToSiteVPNFull())
	c.takeWrites()
	return col, c, r
}

// siteToSiteVPNStoredID is the id of the first network the fake creates.
const siteToSiteVPNStoredID = "000000000000000000000001"

// The controller serves the key, so an import finds it.
func TestSiteToSiteVPNImportPlansNothing(t *testing.T) {
	_, c, _ := siteToSiteVPNStored(t)
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	r.importID(t, siteToSiteVPNStoredID)
	r.requireNoChanges(t, siteToSiteVPNFull())
}

func TestSiteToSiteVPNRemovedKeyLeavesStoredKey(t *testing.T) {
	col, _, r := siteToSiteVPNStored(t)
	config := siteToSiteVPNFull()
	delete(config, "pre_shared_key")
	r.apply(t, config)
	r.requireNoChanges(t, config)
	if got := col.docs[0]["x_ipsec_pre_shared_key"]; got != "placeholder-key-one" {
		t.Errorf("the stored key = %v after it left the configuration, want it kept", got)
	}
}

// A tunnel whose key this resource does not hold, as after an import or with
// the key managed elsewhere.
func TestSiteToSiteVPNUpdateWithoutKey(t *testing.T) {
	c := newWireController(t, siteToSiteVPNCollection())
	r := newWireResource(t, c.url, "unifi_site_to_site_vpn")
	r.apply(t, siteToSiteVPNBase())
	config := merged(siteToSiteVPNBase(), map[string]any{"name": "office"})
	r.apply(t, config)
	r.requireNoChanges(t, config)
}

func TestSiteToSiteVPNRemovedAttributesStay(t *testing.T) {
	_, _, r := siteToSiteVPNStored(t)
	config := merged(siteToSiteVPNBase(), map[string]any{
		"remote_subnets": []any{"10.20.0.0/24", "10.21.0.0/24"},
		"pre_shared_key": "placeholder-key-one",
	})
	r.apply(t, config)
	r.requireAttr(t, "local_ip", "198.51.100.4")
	r.requireAttr(t, "route_distance", 30)
	r.requireNoChanges(t, config)
}

func TestSiteToSiteVPNDroppedValueIsSeen(t *testing.T) {
	col, _, r := siteToSiteVPNStored(t)
	col.store = func(body map[string]any) { delete(body, "ipsec_local_ip") }
	col.docs[0]["ipsec_local_ip"] = "198.51.100.4"
	config := merged(siteToSiteVPNFull(), map[string]any{"local_ip": "198.51.100.5"})
	r.tryApply(t, r.config(t, config))
	if changes := r.changes(t, config); len(changes) == 0 {
		t.Error("a local_ip the controller dropped plans nothing")
	}
}

func TestSiteToSiteVPNWithheldKeyPlansNothing(t *testing.T) {
	col, _, r := siteToSiteVPNStored(t)
	col.answer = func(doc map[string]any) { delete(doc, "x_ipsec_pre_shared_key") }
	r.requireNoChanges(t, siteToSiteVPNFull())
}

func TestSiteToSiteVPNUnmodelledKeySurvives(t *testing.T) {
	col, _, r := siteToSiteVPNStored(t)
	col.docs[0]["future_key"] = "kept"
	r.apply(t, merged(siteToSiteVPNFull(), map[string]any{"name": "office"}))
	if got := col.docs[0]["future_key"]; got != "kept" {
		t.Errorf("future_key = %v after an update, want it kept", got)
	}
}

func TestSiteToSiteVPNDriftIsSeen(t *testing.T) {
	col, _, r := siteToSiteVPNStored(t)
	col.docs[0]["ipsec_peer_ip"] = "203.0.113.77"
	if changes := r.changes(t, siteToSiteVPNFull()); len(changes) == 0 {
		t.Error("a peer_ip changed on the controller plans nothing")
	}
}

// The three IKE attributes each have two keys: ipsec_ike_* for UniFi OS
// gateways and the older name for the USG.
var siteToSiteVPNIKEReads = []struct {
	name             string
	stored           map[string]any
	encryption, hash any
	dhGroup          any
}{
	{"neither", nil, nil, nil, nil},
	{"both", map[string]any{
		"ipsec_encryption": "aes128", "ipsec_hash": "sha1", "ipsec_dh_group": 2,
		"ipsec_ike_encryption": "aes256", "ipsec_ike_hash": "sha512", "ipsec_ike_dh_group": 19,
	}, "aes256", "sha512", 19},
	{"old only", map[string]any{
		"ipsec_encryption": "aes128", "ipsec_hash": "sha1", "ipsec_dh_group": 2,
	}, "aes128", "sha1", nil},
	{"new only", map[string]any{
		"ipsec_ike_encryption": "aes256", "ipsec_ike_hash": "sha512", "ipsec_ike_dh_group": 19,
	}, "aes256", "sha512", 19},
	// A group the old key does not accept must not be copied into it.
	{"a newer group", map[string]any{"ipsec_ike_dh_group": 31}, nil, nil, 31},
}

var siteToSiteVPNIKEKeys = []string{
	"ipsec_encryption", "ipsec_hash", "ipsec_dh_group",
	"ipsec_ike_encryption", "ipsec_ike_hash", "ipsec_ike_dh_group",
}

func TestSiteToSiteVPNUnconfiguredIKE(t *testing.T) {
	for _, c := range siteToSiteVPNIKEReads {
		t.Run(c.name, func(t *testing.T) {
			col := siteToSiteVPNCollection()
			controller := newWireController(t, col)
			r := newWireResource(t, controller.url, "unifi_site_to_site_vpn")
			r.apply(t, siteToSiteVPNBase())
			maps.Copy(col.docs[0], c.stored)
			r.requireNoChanges(t, siteToSiteVPNBase())
			r.requireAttr(t, "ike_encryption", c.encryption)
			r.requireAttr(t, "ike_hash", c.hash)
			r.requireAttr(t, "ike_dh_group", c.dhGroup)

			controller.takeWrites()
			config := merged(siteToSiteVPNBase(), map[string]any{"name": "office"})
			r.apply(t, config)
			r.requireNoChanges(t, config)
			for _, write := range controller.takeWrites() {
				body, err := json.Marshal(write.Body)
				if err != nil {
					t.Fatal(err)
				}
				for _, key := range siteToSiteVPNIKEKeys {
					if strings.Contains(string(body), `"`+key+`"`) {
						t.Errorf("an unrelated update wrote %s: %s", key, body)
					}
				}
			}
		})
	}
}

// 0.118.3 wrote a configured group to ipsec_dh_group alone, which a UniFi OS
// gateway never reads, so it plans once and is applied to both keys.
func TestSiteToSiteVPNGroupStoredUnderOldKey(t *testing.T) {
	col := siteToSiteVPNCollection()
	controller := newWireController(t, col)
	r := newWireResource(t, controller.url, "unifi_site_to_site_vpn")
	r.apply(t, siteToSiteVPNBase())
	col.docs[0]["ipsec_dh_group"] = 14
	config := merged(siteToSiteVPNBase(), map[string]any{"ike_dh_group": 14})
	requireDiffers(t, r.changes(t, config), []string{"ike_dh_group"})
	r.apply(t, config)
	r.requireNoChanges(t, config)
	for _, key := range []string{"ipsec_dh_group", "ipsec_ike_dh_group"} {
		if got := fmt.Sprint(col.docs[0][key]); got != "14" {
			t.Errorf("%s = %s, want 14", key, got)
		}
	}
}

// State as 0.118.3 stored it for a tunnel with nothing configured, holding
// what it read from the old keys.
func TestSiteToSiteVPNReleasedStatePlansNothing(t *testing.T) {
	col := siteToSiteVPNCollection()
	controller := newWireController(t, col)
	r := newWireResource(t, controller.url, "unifi_site_to_site_vpn")
	r.apply(t, siteToSiteVPNBase())
	maps.Copy(col.docs[0], map[string]any{"ipsec_encryption": "aes128", "ipsec_hash": "sha1", "ipsec_dh_group": 14})
	controller.takeWrites()
	loadState(t, r, communityInstance{SchemaVersion: 1, IdentitySchemaVersion: 1, Attributes: json.RawMessage(`{
		"id": "000000000000000000000001", "site": "default", "name": "branch", "enabled": true,
		"interface": "wan", "peer_ip": "203.0.113.9", "key_exchange": "ikev2",
		"remote_subnets": ["10.20.0.0/24"], "dynamic_routing": false, "pfs": false,
		"ike_encryption": "aes128", "ike_hash": "sha1", "ike_dh_group": 14
	}`), Identity: json.RawMessage(`{"id": "000000000000000000000001", "site": "default"}`)})
	r.requireNoChanges(t, siteToSiteVPNBase())
	if writes := controller.takeWrites(); len(writes) > 0 {
		t.Errorf("loading the state wrote %v", writes)
	}
}

// Network 10 and 11 give a tunnel written without an ESP cipher or hash the
// IKE ones.
func TestSiteToSiteVPNUnconfiguredESPFollowsIKE(t *testing.T) {
	col := siteToSiteVPNCollection()
	col.store = func(body map[string]any) {
		for esp, ike := range map[string]string{"ipsec_esp_encryption": "ipsec_encryption", "ipsec_esp_hash": "ipsec_hash"} {
			if _, sent := body[esp]; !sent {
				body[esp] = body[ike]
			}
		}
	}
	r := newWireResource(t, newWireController(t, col).url, "unifi_site_to_site_vpn")
	r.apply(t, merged(siteToSiteVPNBase(), map[string]any{"ike_encryption": "aes256", "ike_hash": "sha256"}))
	config := merged(siteToSiteVPNBase(), map[string]any{"ike_encryption": "aes128", "ike_hash": "sha1"})
	r.apply(t, config)
	r.requireAttr(t, "esp_encryption", "aes128")
	r.requireAttr(t, "esp_hash", "sha1")
	r.requireNoChanges(t, config)
}

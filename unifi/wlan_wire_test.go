package unifi

import (
	"maps"
	"strings"
	"testing"
)

func merged(base, extra map[string]any) map[string]any {
	out := maps.Clone(base)
	maps.Copy(out, extra)
	return out
}

func wlanCollection() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/wlanconf", v1: true}
}

func apGroupCollection() *wireCollection {
	return &wireCollection{path: "/v2/api/site/default/apgroups", docs: []map[string]any{
		{"_id": "aaaaaaaaaaaaaaaaaaaaaaa1", "name": "first", "device_macs": []any{}},
		{
			"_id": "aaaaaaaaaaaaaaaaaaaaaaa2", "name": "All APs", "attr_hidden_id": "default",
			"attr_no_delete": true, "device_macs": []any{},
		},
	}}
}

func wlanBase() map[string]any {
	return map[string]any{"name": "lab", "security": "wpapsk", "user_group_id": "ug1", "network_id": "net1"}
}

func TestWLANWire(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	with := func(extra map[string]any) map[string]any { return merged(wlanBase(), extra) }
	requireWire(t, "wlan", c, r, []wireStep{
		{"create with a plain passphrase", with(map[string]any{"passphrase": "correct-horse"})},
		{"change one attribute", with(map[string]any{"passphrase": "correct-horse", "hide_ssid": true})},
		{"set every hook-shaped attribute", with(map[string]any{
			"passphrase":                     "battery-staple",
			"wlan_band":                      "5g",
			"wlan_bands":                     []any{"5g"},
			"minimum_data_rate_2g_kbps":      6000,
			"mac_filter":                     map[string]any{"enabled": true, "policy": "allow", "list": []any{"aa:bb:cc:dd:ee:ff"}},
			"private_preshared_keys_enabled": true,
			"private_preshared_keys":         []any{map[string]any{"network_id": "net1", "password": "ppsk-secret"}},
			"schedule": []any{map[string]any{
				"day_of_week": "mon", "start_hour": 8, "start_minute": 30, "duration": "2h0m0s", "name": "early",
			}},
			"vlan": 20, "vlan_enabled": true, "dtim_mode": "custom", "dtim_na": 3,
			"roaming_assistant_na_enabled": true, "roaming_assistant_na_rssi": -70,
			"bc_filter_list": []any{"aa:bb:cc:dd:ee:01"}, "radius_profile_id": "rad1",
		})},
	})
}

func TestWLANWriteOnlyWire(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	with := func(extra map[string]any) map[string]any { return merged(wlanBase(), extra) }
	requireWire(t, "wlan_write_only", c, r, []wireStep{
		{"create", with(map[string]any{"passphrase_wo": "correct-horse", "passphrase_wo_version": 1})},
		{"change another attribute", with(map[string]any{
			"passphrase_wo": "correct-horse", "passphrase_wo_version": 1, "hide_ssid": true,
		})},
		{"rotate", with(map[string]any{
			"passphrase_wo": "battery-staple", "passphrase_wo_version": 2, "hide_ssid": true,
		})},
	})
}

// storedWLAN is a WLAN someone made in the UniFi UI, with every value the
// configuration in wlanBase leaves to the schema defaults.
func storedWLAN(t *testing.T) *wireCollection {
	t.Helper()
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))
	return col
}

const wlanID = "000000000000000000000001"

// Someone who configures passphrase must see an empty plan after an import,
// whether they import by id or by SSID.
func TestWLANImportReadsThePassphrase(t *testing.T) {
	for _, handle := range []string{wlanID, "lab", "default:" + wlanID} {
		t.Run(handle, func(t *testing.T) {
			c := newWireController(t, storedWLAN(t), apGroupCollection())
			r := newWireResource(t, c.url, "unifi_wlan")
			r.importID(t, handle)
			r.requireAttr(t, "passphrase", "correct-horse")
			r.requireNoChanges(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))
		})
	}
}

// An open network keeps whatever passphrase it last had; importing one must
// not put a secret in state that no configuration will ever name.
func TestWLANImportOfAnOpenNetworkReadsNoPassphrase(t *testing.T) {
	col := storedWLAN(t)
	col.docs[0]["security"] = "open"
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.importID(t, wlanID)
	r.requireAttr(t, "passphrase", nil)
	r.requireNoChanges(t, merged(wlanBase(), map[string]any{"security": "open"}))
}

// Someone who configures passphrase_wo gets one in-place update after an
// import, which takes the secret out of state, and then empty plans.
func TestWLANImportThenWriteOnly(t *testing.T) {
	c := newWireController(t, storedWLAN(t), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.importID(t, wlanID)
	config := merged(wlanBase(), map[string]any{"passphrase_wo": "correct-horse", "passphrase_wo_version": 1})
	r.apply(t, config)
	r.requireAttr(t, "passphrase", nil)
	r.requireAttr(t, "passphrase_wo", nil)
	r.requireNoChanges(t, config)
}

// Someone who leaves the passphrase to the UI gets one update that takes it
// out of state and leaves the controller's alone.
func TestWLANImportWithoutConfiguringAPassphrase(t *testing.T) {
	col := storedWLAN(t)
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.importID(t, wlanID)
	r.apply(t, wlanBase())
	if got := col.docs[0]["x_passphrase"]; got != "correct-horse" {
		t.Errorf("x_passphrase = %v, want it untouched", got)
	}
	r.requireNoChanges(t, wlanBase())
}

// A write-only passphrase is never read back into state by a refresh.
func TestWLANRefreshLeavesAWriteOnlyPassphraseOut(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase_wo": "correct-horse", "passphrase_wo_version": 1}))
	r.refresh(t)
	r.requireAttr(t, "passphrase", nil)
}

// Moving from passphrase to passphrase_wo writes the new value and drops the
// old one from state.
func TestWLANMoveToWriteOnly(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase_wo": "battery-staple"}))
	if got := col.docs[0]["x_passphrase"]; got != "battery-staple" {
		t.Errorf("x_passphrase = %v, want the write-only value", got)
	}
	r.requireAttr(t, "passphrase", nil)
}

// A controller withholds secrets from a view-only login. The stored
// passphrase stands, through a refresh and through an apply's answer.
func TestWLANWithheldPassphraseIsKept(t *testing.T) {
	col := wlanCollection()
	col.answer = func(doc map[string]any) { delete(doc, "x_passphrase") }
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	config := merged(wlanBase(), map[string]any{"passphrase": "correct-horse"})
	r.apply(t, config)
	r.requireAttr(t, "passphrase", "correct-horse")
	r.requireNoChanges(t, config)
}

// A controller that accepts a write and stores something else must not be
// reported as success: state holds what the controller stored, and the error
// names the attribute.
func TestWLANDroppedWriteIsReported(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))

	col.store = func(body map[string]any) { delete(body, "hide_ssid") }
	diags, _ := r.tryApply(t, r.config(t, merged(wlanBase(), map[string]any{
		"passphrase": "correct-horse", "hide_ssid": true,
	})))
	if text := protoErrorText(diags); !strings.Contains(text, "hide_ssid") {
		t.Errorf("a dropped hide_ssid was not reported: %q", text)
	}
	r.requireAttr(t, "hide_ssid", false)
}

// On create an error would taint the WLAN, and the next apply would replace a
// working network.
func TestWLANDroppedOnCreateWarns(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	col.store = func(body map[string]any) { delete(body, "hide_ssid") }
	set := merged(wlanBase(), map[string]any{"passphrase": "correct-horse", "hide_ssid": true})

	diags, inconsistent := r.tryApply(t, r.config(t, set))
	requireNoProtoErrors(t, "ApplyResourceChange", diags)
	if len(inconsistent) != 0 {
		t.Errorf("core would refuse the new state: %v", inconsistent)
	}
	if len(diags) != 1 || !strings.Contains(diags[0].Detail, "hide_ssid") {
		t.Errorf("diagnostics = %v, want one warning naming hide_ssid", diags)
	}
	r.refresh(t)
	r.requireAttr(t, "hide_ssid", false)
}

// viewOnlyWLAN is what Network 11 leaves out for a view-only login. It shows
// an unset mac_filter policy as "", as it does to everyone.
func viewOnlyWLAN(doc map[string]any) {
	delete(doc, "x_passphrase")
	delete(doc, "x_iapp_key")
	doc["mac_filter_policy"] = ""
}

// A view-only login plans nothing: neither the passphrase it was not shown,
// nor the mac_filter whose unset policy any other change makes unknown.
func TestWLANViewOnlyRefreshPlansNothing(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	config := merged(wlanBase(), map[string]any{
		"passphrase": "correct-horse", "mac_filter": map[string]any{"enabled": false},
	})
	r.apply(t, config)
	r.requireNoChanges(t, config)
	col.docs[0]["x_iapp_key"] = "0123456789abcdef0123456789abcdef"
	col.answer = viewOnlyWLAN
	r.requireNoChanges(t, config)
	r.requireAttr(t, "passphrase", "correct-horse")
}

// Why a view-only plan listed mac_filter beside the passphrase: the framework
// marks an unset computed member unknown once anything else differs, and the
// controller stores no policy that could stand in for it.
func TestWLANAnyChangeMakesAnUnsetMacFilterPolicyUnknown(t *testing.T) {
	col := wlanCollection()
	col.answer = viewOnlyWLAN
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	config := merged(wlanBase(), map[string]any{
		"passphrase": "correct-horse", "mac_filter": map[string]any{"enabled": false},
	})
	r.apply(t, config)
	r.refresh(t)
	for name, tc := range map[string]struct {
		config map[string]any
		known  bool
	}{
		"nothing else": {config, true},
		"another name": {merged(config, map[string]any{"name": "lab2"}), false},
	} {
		planned, _ := r.plan(t, r.config(t, tc.config))
		if known := members(t, planned)["mac_filter"].IsFullyKnown(); known != tc.known {
			t.Errorf("changing %s: mac_filter known = %v, want %v", name, known, tc.known)
		}
	}
}

// A network someone opened in the UI has no passphrase, which is not the same
// as one that was withheld.
func TestWLANOpenedOnTheControllerReadsNoPassphrase(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))
	col.docs[0]["security"] = "open"
	delete(col.docs[0], "x_passphrase")
	r.refresh(t)
	r.requireAttr(t, "passphrase", nil)
}

// The controller may change what nobody configured. That is not an error, and
// the next refresh shows it.
func TestWLANUnconfiguredValueMayChange(t *testing.T) {
	col := wlanCollection()
	col.store = func(body map[string]any) { body["pmf_mode"] = "optional" }
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse"}))
	r.requireAttr(t, "pmf_mode", "disabled")
	r.refresh(t)
	r.requireAttr(t, "pmf_mode", "optional")
}

// Removing an attribute this surface has no way to clear says so instead of
// leaving a plan that never empties.
func TestWLANRemovedVLANIsReported(t *testing.T) {
	c := newWireController(t, wlanCollection(), apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	config := merged(wlanBase(), map[string]any{"passphrase": "correct-horse"})
	r.apply(t, merged(config, map[string]any{"vlan": 20, "vlan_enabled": true}))
	diags, _ := r.tryApply(t, r.config(t, config))
	if text := protoErrorText(diags); !strings.Contains(text, "vlan") {
		t.Errorf("a vlan the controller kept was not reported: %q", text)
	}
	r.requireAttr(t, "vlan", 20)
}

// A WLAN stored without iapp_enabled and usergroup_id can be imported and then
// changed: the controller fills both in on any write and ignores false and "".
func TestWLANStoredWithoutItsDefaultsIsAdopted(t *testing.T) {
	col := wlanCollection()
	col.docs = []map[string]any{{
		"_id": "aaaaaaaaaaaaaaaaaaaaaaa3", "name": "lab", "security": "wpapsk", "x_passphrase": "correct-horse",
	}}
	col.store = func(body map[string]any) { body["iapp_enabled"], body["usergroup_id"] = true, "ug1" }
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.importID(t, "aaaaaaaaaaaaaaaaaaaaaaa3")
	r.requireAttr(t, "iapp_enabled", nil)
	r.requireAttr(t, "user_group_id", "")

	config := map[string]any{"name": "lab", "security": "wpapsk", "passphrase": "battery-staple"}
	r.apply(t, config)
	r.requireNoChanges(t, config)
	r.requireAttr(t, "iapp_enabled", true)
	r.requireAttr(t, "user_group_id", "ug1")
}

// The controller keeps a minimum rate whose switch is off. A change of
// something else must not turn it on.
func TestWLANMinimumRateStaysOff(t *testing.T) {
	col := storedWLAN(t)
	col.docs[0]["minrate_ng_data_rate_kbps"], col.docs[0]["minrate_na_data_rate_kbps"] = 1000, 6000
	r := newWireResource(t, newWireController(t, col, apGroupCollection()).url, "unifi_wlan")
	r.importID(t, wlanID)
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase": "correct-horse", "hide_ssid": true}))
	for _, flag := range []string{"minrate_ng_enabled", "minrate_na_enabled"} {
		if col.docs[0][flag] != false {
			t.Errorf("hiding the SSID turned %s on", flag)
		}
	}
}

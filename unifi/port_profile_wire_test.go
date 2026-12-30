package unifi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	portProfileLAN    = "0000000000000000000000a0"
	portProfileOffice = "0000000000000000000000a1"
	portProfileGuest  = "0000000000000000000000a2"
	portProfileIoT    = "0000000000000000000000a3"
	portProfileWAN    = "0000000000000000000000a4"
)

// portProfileNetworks has three networks a port can carry tagged, one without
// a VLAN and one of another purpose.
func portProfileNetworks() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/networkconf", v1: true, docs: []map[string]any{
		{"_id": portProfileLAN, "name": "lan", "purpose": "corporate"},
		{"_id": portProfileIoT, "name": "iot", "purpose": "vlan-only", "vlan": 30, "vlan_enabled": true},
		{"_id": portProfileOffice, "name": "office", "purpose": "corporate", "vlan": 10, "vlan_enabled": true},
		{"_id": portProfileGuest, "name": "guest", "purpose": "guest", "vlan": 20, "vlan_enabled": true},
		{"_id": portProfileWAN, "name": "wan", "purpose": "wan", "vlan": 99, "vlan_enabled": true},
	}}
}

func portProfileCollections() []*wireCollection {
	return []*wireCollection{
		{path: "/api/s/default/rest/portconf", v1: true},
		portProfileNetworks(),
		{path: "/api/s/branch/rest/portconf", v1: true},
		{path: "/api/s/branch/rest/networkconf", v1: true},
	}
}

// portProfileIdentity is a controller that has an 802.1X identity policy on
// every profile, which the resource only reads.
func portProfileIdentity() []*wireCollection {
	collections := portProfileCollections()
	collections[0].store = func(body map[string]any) {
		for key, value := range map[string]any{
			"dot1x_identity_scope": "user_groups", "dot1x_identity_ulp_user_group_ids": []any{"group-1"},
			"dot1x_identity_ulp_user_ids": []any{"user-1"},
		} {
			if body[key] == nil {
				body[key] = value
			}
		}
	}
	return collections
}

func portProfileWith(extra map[string]any) map[string]any {
	return merged(map[string]any{"name": "desk"}, extra)
}

func portProfileFull() map[string]any {
	return portProfileWith(map[string]any{
		"autoneg": true, "dot1x_ctrl": "mac_based", "dot1x_idle_timeout": "5m0s",
		"egress_rate_limit_kbps": 5000, "egress_rate_limit_kbps_enabled": true, "fec_mode": "rs-fec", "forward": "native",
		"full_duplex": true, "isolation": true, "lldpmed_enabled": true, "lldpmed_notify_enabled": true,
		"multicast_router_networkconf_ids": []any{portProfileOffice}, "native_networkconf_id": portProfileOffice,
		"op_mode": "switch", "poe_mode": "auto", "port_keepalive_enabled": true,
		"port_security_enabled": true, "port_security_mac_address": []any{"00:11:22:33:44:55", "00:11:22:33:44:66"},
		"priority_queue1_level": 10, "priority_queue2_level": 20, "priority_queue3_level": 30, "priority_queue4_level": 40,
		"setting_preference": "manual", "speed": 1000,
		"stormctrl_bcast_enabled": true, "stormctrl_bcast_level": 11,
		"stormctrl_mcast_enabled": true, "stormctrl_mcast_level": 12,
		"stormctrl_ucast_enabled": true, "stormctrl_ucast_level": 13, "stormctrl_type": "level",
		"stp_port_mode": true, "voice_networkconf_id": portProfileGuest,
	})
}

func portProfileSteps() []wireStep {
	return []wireStep{
		{"create", portProfileWith(nil)},
		{"change the name", portProfileWith(map[string]any{"name": "desk-2"})},
		{"set every attribute", portProfileFull()},
		{"every zero", merged(portProfileFull(), map[string]any{
			"autoneg": false, "dot1x_ctrl": "force_unauthorized", "dot1x_idle_timeout": "0s",
			"egress_rate_limit_kbps_enabled": false, "fec_mode": "disabled", "full_duplex": false, "isolation": false,
			"lldpmed_enabled": false, "lldpmed_notify_enabled": false,
			"multicast_router_networkconf_ids": []any{}, "poe_mode": "off", "port_keepalive_enabled": false,
			"port_security_enabled": false, "port_security_mac_address": []any{},
			"priority_queue1_level": 0, "priority_queue2_level": 0, "priority_queue3_level": 0, "priority_queue4_level": 0,
			"setting_preference": "auto", "speed": 10,
			"stormctrl_bcast_enabled": false, "stormctrl_bcast_level": 0,
			"stormctrl_mcast_enabled": false, "stormctrl_mcast_level": 0,
			"stormctrl_ucast_enabled": false, "stormctrl_ucast_level": 0, "stp_port_mode": false,
		})},
	}
}

func portProfileRates(rate int) map[string]any {
	return portProfileWith(map[string]any{
		"stormctrl_type": "rate", "stormctrl_bcast_enabled": true, "stormctrl_bcast_rate": rate,
		"stormctrl_mcast_enabled": true, "stormctrl_mcast_rate": rate, "stormctrl_ucast_enabled": true, "stormctrl_ucast_rate": rate,
	})
}

func portProfileLevels() map[string]any {
	return portProfileWith(map[string]any{
		"stormctrl_type": "level", "stormctrl_bcast_enabled": true, "stormctrl_bcast_level": 20,
		"stormctrl_mcast_enabled": true, "stormctrl_mcast_level": 20, "stormctrl_ucast_enabled": true, "stormctrl_ucast_level": 20,
	})
}

func portProfileTagged(ids ...any) map[string]any {
	return portProfileWith(map[string]any{"tagged_networkconf_ids": ids})
}

func portProfileExcluded(ids ...any) map[string]any {
	return portProfileWith(map[string]any{"excluded_networkconf_ids": ids})
}

func portProfileMode(mode string, extra map[string]any) map[string]any {
	return portProfileWith(merged(map[string]any{"tagged_vlan_mgmt": mode}, extra))
}

func portProfileVLANSteps() []wireStep {
	return []wireStep{
		{"create with two tagged networks", portProfileTagged(portProfileGuest, portProfileOffice)},
		{"one tagged network", portProfileTagged(portProfileOffice)},
		{"the native network is not in the exclusions", merged(portProfileTagged(portProfileOffice), map[string]any{"native_networkconf_id": portProfileIoT})},
		{"no tagged network", portProfileTagged()},
		{"every network but the native one", portProfileTagged(portProfileGuest, portProfileOffice)},
		{"exclusions, given out of order", portProfileExcluded(portProfileIoT, portProfileGuest)},
		{"no exclusion", portProfileExcluded()},
		{"mode auto", portProfileMode("auto", nil)},
		{"mode block_all", portProfileMode("block_all", nil)},
		{"mode custom without a list", portProfileMode("custom", nil)},
		{"modes and forward spelled out", portProfileMode("custom", map[string]any{
			"forward": "customize", "tagged_networkconf_ids": []any{portProfileGuest},
		})},
		{"mode auto with its forward", portProfileMode("auto", map[string]any{"forward": "all"})},
		{"nothing about VLANs", portProfileWith(map[string]any{"name": "desk-2"})},
	}
}

func portProfileForwardSteps() []wireStep {
	return []wireStep{
		{"create forwarding everything", portProfileWith(map[string]any{"forward": "all"})},
		{"customize without a mode", portProfileWith(map[string]any{"forward": "customize"})},
		{"disabled", portProfileWith(map[string]any{"forward": "disabled"})},
		{"native", portProfileWith(map[string]any{"forward": "native"})},
	}
}

func portProfileScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"port_profile":             {steps: portProfileSteps()},
		"port_profile_create_full": {steps: []wireStep{{"create", portProfileFull()}}},
		"port_profile_nameless":    {steps: []wireStep{{"create with nothing set", map[string]any{}}}},
		"port_profile_rates": {steps: []wireStep{
			{"create", portProfileRates(1000)},
			{"change", portProfileRates(2000)},
			{"zero", portProfileRates(0)},
			{"back to a rate", portProfileRates(1000)},
			{"levels", portProfileLevels()},
		}},
		"port_profile_vlans":   {steps: portProfileVLANSteps()},
		"port_profile_forward": {steps: portProfileForwardSteps()},
		"port_profile_empty": {steps: []wireStep{{"create with empty strings", map[string]any{
			"name": "", "native_networkconf_id": "", "voice_networkconf_id": "",
		}}}},
		"port_profile_site": {steps: []wireStep{
			{"create in another site", portProfileWith(map[string]any{"site": "branch"})},
			{"change one attribute", portProfileWith(map[string]any{"site": "branch", "isolation": true})},
		}},
	}
}

func TestPortProfileWire(t *testing.T) {
	runWireScenarios(t, "unifi_port_profile", portProfileCollections, portProfileScenarios())
	runWireScenarios(t, "unifi_port_profile", portProfileIdentity, map[string]wireScenario{
		"port_profile_identity": {steps: []wireStep{
			{"create", portProfileWith(nil)}, {"change the name", portProfileWith(map[string]any{"name": "desk-2"})},
		}},
	})
}

func TestPortProfileWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_port_profile", map[string]string{
		`site=""`: "an empty site is the provider's own site, as if unset",
	}, portProfileScenarios())
}

func portProfileFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_port_profile", portProfileCollections, config}
}

func TestPortProfileTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	traps := map[string]wireTrap{
		"tagged to excluded":     {"", pair(portProfileTagged(portProfileOffice), portProfileExcluded(portProfileOffice))},
		"tagged to nothing":      {"", pair(portProfileTagged(portProfileOffice), portProfileWith(nil))},
		"tagged to auto":         {"", pair(portProfileTagged(portProfileOffice), portProfileMode("auto", nil))},
		"excluded to block_all":  {"", pair(portProfileExcluded(portProfileOffice), portProfileMode("block_all", nil))},
		"level to rate":          {"", pair(portProfileLevels(), portProfileRates(1000))},
		"rate to level":          {"", pair(portProfileRates(1000), portProfileLevels())},
		"name emptied":           {"", pair(portProfileWith(nil), map[string]any{"name": ""})},
		"native network emptied": {"", pair(portProfileFull(), merged(portProfileFull(), map[string]any{"native_networkconf_id": ""}))},
		"voice network emptied":  {"", pair(portProfileFull(), merged(portProfileFull(), map[string]any{"voice_networkconf_id": ""}))},
		"MAC addresses in capital": {"", pair(portProfileWith(nil), portProfileWith(map[string]any{
			"port_security_enabled": true, "port_security_mac_address": []any{"AA:BB:CC:00:11:22"},
		}))},
		"another spelling of a duration": {"", pair(portProfileWith(nil), portProfileWith(map[string]any{"dot1x_idle_timeout": "300s"}))},
	}
	for _, attribute := range []string{
		"lldpmed_notify_enabled", "name", "port_security_mac_address", "priority_queue1_level", "priority_queue2_level",
		"priority_queue3_level", "priority_queue4_level", "stormctrl_bcast_level", "stormctrl_mcast_level",
		"stormctrl_ucast_level", "voice_networkconf_id",
	} {
		traps[attribute+" removed"] = wireTrap{"", pair(portProfileFull(), merged(portProfileFull(), map[string]any{attribute: nil}))}
	}
	runWireTraps(t, "unifi_port_profile", portProfileCollections, traps)
}

// The controller refuses to clear these, or was never asked to.
func TestPortProfileRemovalIsReported(t *testing.T) {
	for _, attribute := range []string{
		"egress_rate_limit_kbps", "fec_mode", "multicast_router_networkconf_ids", "poe_mode", "speed", "stormctrl_type",
	} {
		portProfileFixture(portProfileFull()).requireRemovalReported(t, attribute)
	}
}

// The threshold of the kind that is not in use stays as it is.
func TestPortProfileStormSwapSendsOneKind(t *testing.T) {
	for unused, configs := range map[string][2]map[string]any{
		"level": {portProfileLevels(), portProfileRates(1000)}, "rate": {portProfileRates(1000), portProfileLevels()},
	} {
		_, c, r := portProfileFixture(configs[0]).apply(t)
		r.apply(t, configs[1])
		for key := range c.takeWrites()[0].Body {
			if strings.HasPrefix(key, "stormctrl_") && strings.HasSuffix(key, "_"+unused) {
				t.Errorf("the update sends %s", key)
			}
		}
	}
}

func TestPortProfileRefusals(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"no VLAN, and a WAN": portProfileTagged(portProfileOffice, portProfileLAN, portProfileWAN),
		"native":             merged(portProfileTagged(portProfileOffice), map[string]any{"native_networkconf_id": portProfileOffice}),
	} {
		_, c, r := portProfileFixture(portProfileWith(nil)).apply(t)
		diags, _ := r.tryApply(t, r.config(t, config))
		if got := protoErrorText(diags); !strings.Contains(got, "not eligible tagged networks") {
			t.Errorf("%s: got %q", name, got)
		}
		if writes := c.takeWrites(); len(writes) > 0 {
			t.Errorf("%s: sent %v", name, writes)
		}
	}
}

func TestPortProfileImportThenEmptyPlan(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"every attribute": portProfileFull(), "tagged": portProfileTagged(portProfileOffice),
		"excluded": portProfileExcluded(portProfileOffice),
	} {
		t.Run(name, func(t *testing.T) { portProfileFixture(config).requireImport(t, networkID) })
	}
}

func TestPortProfileImportOfNotifyOff(t *testing.T) {
	skipKnown(t, "an import reads lldpmed_notify_enabled = false as unset, so the next plan sets it again")
	portProfileFixture(portProfileWith(map[string]any{"lldpmed_notify_enabled": false})).requireImport(t, networkID)
}

func TestPortProfileUnmodelledKeySurvives(t *testing.T) {
	portProfileFixture(portProfileWith(nil)).requireUnmodelledKeySurvives(t, map[string]any{"name": "desk-2"})
}

func TestPortProfileDriftIsSeen(t *testing.T) {
	for wire, drift := range map[string]struct {
		attribute string
		value     any
	}{
		"isolation": {"isolation", false}, "dot1x_ctrl": {"dot1x_ctrl", "auto"}, "forward": {"forward", "all"},
		"speed": {"speed", 100}, "native_networkconf_id": {"native_networkconf_id", portProfileIoT},
		"lldpmed_notify_enabled": {"lldpmed_notify_enabled", false}, "dot1x_idle_timeout": {"dot1x_idle_timeout", 60},
		"port_security_mac_address": {"port_security_mac_address", []any{"00:11:22:33:44:77"}},
		"stormctrl_bcast_level":     {"stormctrl_bcast_level", 50}, "poe_mode": {"poe_mode", "off"},
	} {
		portProfileFixture(portProfileFull()).requireDriftSeen(t, drift.attribute, map[string]any{wire: drift.value})
	}
	portProfileFixture(portProfileTagged(portProfileOffice)).requireDriftSeen(t, "tagged_networkconf_ids",
		map[string]any{"excluded_networkconf_ids": []any{portProfileIoT}})
	portProfileFixture(portProfileMode("auto", nil)).requireDriftSeen(t, "tagged_vlan_mgmt",
		map[string]any{"tagged_vlan_mgmt": "block_all"})
}

func TestPortProfileDroppedValueIsSeen(t *testing.T) {
	portProfileFixture(portProfileFull()).requireDroppedValueSeen(t, "speed", "speed")
}

// A network made later is not among the exclusions, so the profile carries it
// until the next plan excludes it.
func TestPortProfileNewNetworkIsSeen(t *testing.T) {
	config := portProfileTagged(portProfileOffice)
	_, c, r := portProfileFixture(config).apply(t)
	added := "0000000000000000000000a9"
	c.collections[1].docs = append(c.collections[1].docs, map[string]any{
		"_id": added, "name": "lab", "purpose": "corporate", "vlan": 40, "vlan_enabled": true,
	})
	requireChangeOf(t, r.changes(t, config), "tagged_networkconf_ids")
	r.apply(t, config)
	excluded, _ := c.takeWrites()[0].Body["excluded_networkconf_ids"].([]any)
	if !slices.Contains(excluded, any(added)) {
		t.Errorf("the update excludes %v, want %s among them", excluded, added)
	}
}

// Naming the mode alone is no reason to let the excluded networks through.
func TestPortProfileCustomModeKeepsExclusions(t *testing.T) {
	config := map[string]any{"tagged_vlan_mgmt": "custom"}
	stored := map[string]any{
		"_id": "0000000000000000000000b1", "name": "trunk", "forward": "customize", "tagged_vlan_mgmt": "custom",
		"excluded_networkconf_ids": []any{portProfileIoT},
	}
	collections := portProfileCollections()
	collections[0].docs = []map[string]any{stored}
	r := newWireResource(t, newWireController(t, collections...).url, "unifi_port_profile")
	r.importID(t, "0000000000000000000000b1")
	r.apply(t, merged(config, map[string]any{"name": "uplink", "native_networkconf_id": portProfileLAN}))
	if got := fmt.Sprint(stored["excluded_networkconf_ids"]); got != fmt.Sprint([]any{portProfileIoT}) {
		t.Errorf("the new native network left the exclusions %s", got)
	}
	r.apply(t, merged(config, map[string]any{"name": "uplink", "excluded_networkconf_ids": []any{}}))
	if got := fmt.Sprint(stored["excluded_networkconf_ids"]); got != "[]" {
		t.Errorf("an empty list left the exclusions %s", got)
	}
}

// A profile that says nothing about VLANs leaves what somebody set by hand.
func TestPortProfileKeepsUndeclaredExclusions(t *testing.T) {
	col, _, r := portProfileFixture(portProfileWith(nil)).apply(t)
	col.docs[0]["tagged_vlan_mgmt"], col.docs[0]["forward"] = "custom", "customize"
	col.docs[0]["excluded_networkconf_ids"] = []any{portProfileIoT}
	r.requireNoChanges(t, portProfileWith(nil))
	r.apply(t, portProfileWith(map[string]any{"isolation": true}))
	for key, want := range map[string]any{
		"tagged_vlan_mgmt": "custom", "forward": "customize", "excluded_networkconf_ids": []any{portProfileIoT},
	} {
		if got := col.docs[0][key]; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s = %v after an update, want %v", key, got, want)
		}
	}
}

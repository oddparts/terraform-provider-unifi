package unifi

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	deviceMAC     = "00:15:6d:00:00:03"
	deviceNetwork = "6b088ab956be2b5725b73ba1"
	deviceVoice   = "6b088ab956be2b5725b73ba2"
)

// deviceStored is a device as its collection holds it, with the two managers
// that adopt and forget it. The controller merges radio_table by name and
// member, where it takes every other list whole.
func deviceStored(site string, doc map[string]any) []*wireCollection {
	device := merged(map[string]any{
		"_id": deviceID, "mac": deviceMAC, "name": "switch", "type": "usw", "model": "USMINI", "adopted": true, "state": 1,
	}, doc)
	devices := &wireCollection{
		path: "/api/s/" + site + "/stat/device", writes: "/api/s/" + site + "/rest/device", v1: true,
		docs: []map[string]any{device},
	}
	devices.store = func(body map[string]any) {
		sent, _ := body["radio_table"].([]any)
		if sent == nil {
			return
		}
		held, _ := device["radio_table"].([]any)
		held = slices.Clone(held)
		for _, element := range sent {
			radio, _ := element.(map[string]any)
			for i := range held {
				if stored, _ := held[i].(map[string]any); stored["name"] == radio["name"] {
					held[i] = merged(stored, radio)
				}
			}
		}
		body["radio_table"] = held
	}
	return []*wireCollection{
		devices,
		{path: "/api/s/" + site + "/cmd/devmgr", v1: true, store: func(map[string]any) {
			device["adopted"], device["state"] = true, 1
		}},
		{path: "/api/s/" + site + "/cmd/sitemgr", v1: true},
	}
}

func deviceSwitch() []*wireCollection {
	return deviceStored("default", map[string]any{"config_network": map[string]any{"type": "dhcp"}})
}

func deviceSwitchWithPorts() []*wireCollection {
	uplink := port(1, "uplink")
	uplink["future_key"] = "kept"
	return deviceStored("default", map[string]any{"port_overrides": []any{uplink, port(2, "printer"), port(3, "other")}})
}

func deviceUnadopted() []*wireCollection {
	return deviceStored("default", map[string]any{"adopted": false, "state": 2, "name": ""})
}

func deviceAP() []*wireCollection {
	return deviceStored("default", map[string]any{"type": "uap", "model": "U7PRO", "name": "ap", "radio_table": []any{
		map[string]any{
			"name": "wifi0", "radio": "ng", "channel": "auto", "ht": 20, "tx_power_mode": "auto", "tx_power": "auto",
			"min_rssi_enabled": false, "nss": 2, "max_txpower": 23, "antenna_gain": 4,
		},
		map[string]any{"name": "wifi1", "radio": "na", "channel": "36", "ht": 80, "tx_power_mode": "high", "nss": 4, "dfs": true},
		map[string]any{"name": "wifi2", "radio": "6e", "channel": "37", "ht": 160, "tx_power_mode": "auto", "nss": 2},
	}})
}

func deviceWith(extra map[string]any) map[string]any {
	return merged(map[string]any{"mac": deviceMAC}, extra)
}

func deviceFull() map[string]any {
	return deviceWith(map[string]any{
		"name": "core", "allow_adoption": true, "forget_on_destroy": true, "bandsteering_mode": "prefer_5g",
		"config_network": map[string]any{
			"type": "static", "ip": "10.0.0.5", "netmask": "255.255.255.0", "gateway": "10.0.0.1",
			"dns1": "10.0.0.53", "dns2": "10.0.0.54", "dnssuffix": "example.com", "bonding_enabled": true,
		},
		"disabled": true, "flowctrl_enabled": true, "jumboframe_enabled": true,
		"lcm_brightness": 80, "lcm_brightness_override": true, "lcm_idle_timeout_override": true, "lcm_idle_timeout": "5m0s",
		"lcm_night_mode_begins": "22:00", "lcm_night_mode_ends": "06:00",
		"led_override": "on", "led_override_color": "#0000ff", "led_override_color_brightness": 50,
		"locked": true, "mesh_sta_vap_enabled": true, "mgmt_network_id": deviceNetwork, "outdoor_mode_override": "on",
		"outlet_enabled": true, "outlet_overrides": []any{
			map[string]any{"index": 1, "name": "modem", "relay_state": true, "cycle_enabled": true},
			map[string]any{"index": 2, "name": "lamp", "relay_state": true, "cycle_enabled": false},
		},
		"poe_mode": "auto", "stp_priority": 4096, "stp_version": "rstp", "switch_vlan_enabled": true, "volume": 40,
		"x_baresip_password": "example-password",
	})
}

func deviceSteps() []wireStep {
	return []wireStep{
		{"create with only the MAC", deviceWith(nil)},
		{"change the name", deviceWith(map[string]any{"name": "core"})},
		{"set every attribute", deviceFull()},
		{"every zero", merged(deviceFull(), map[string]any{
			"name": "", "allow_adoption": false, "forget_on_destroy": false, "bandsteering_mode": "off",
			"config_network": map[string]any{"type": "dhcp", "gateway": "", "dns1": "", "dns2": "", "dnssuffix": "", "bonding_enabled": false},
			"disabled":       false, "flowctrl_enabled": false, "jumboframe_enabled": false,
			"lcm_brightness_override": false, "lcm_idle_timeout_override": false,
			"lcm_night_mode_begins": "", "lcm_night_mode_ends": "",
			"led_override": "off", "led_override_color_brightness": 0, "locked": false, "mesh_sta_vap_enabled": false,
			"outdoor_mode_override": "off", "outlet_enabled": false, "outlet_overrides": []any{},
			"poe_mode": "off", "stp_priority": 0, "stp_version": "disabled", "switch_vlan_enabled": false, "volume": 0,
			"x_baresip_password": "",
		})},
	}
}

func deviceOutlet(index int, name string, on bool) map[string]any {
	return map[string]any{"index": index, "name": name, "relay_state": on, "cycle_enabled": false}
}

func deviceBlockSteps() []wireStep {
	static := map[string]any{"config_network": map[string]any{
		"type": "static", "ip": "10.0.0.5", "netmask": "255.255.255.0", "gateway": "10.0.0.1",
	}}
	outlets := func(outlets ...any) map[string]any {
		return deviceWith(map[string]any{"outlet_overrides": outlets})
	}
	return []wireStep{
		{"create with an address and an outlet", merged(outlets(map[string]any{"index": 1, "relay_state": true}), static)},
		{"back to DHCP", merged(outlets(map[string]any{"index": 1, "relay_state": true}),
			map[string]any{"config_network": map[string]any{"type": "dhcp"}})},
		{"another outlet, the first renamed", outlets(deviceOutlet(1, "modem", false), deviceOutlet(2, "lamp", true))},
		{"one outlet less", outlets(deviceOutlet(2, "lamp", true))},
		{"an outlet that leaves members out", outlets(map[string]any{"index": 2, "name": "desk lamp"}, map[string]any{"index": 3, "name": ""})},
		{"blocks removed", deviceWith(map[string]any{"name": "core"})},
	}
}

// devicePortFull sets every member of a port, with the members of one storm
// control kind.
func devicePortFull(index int, extra map[string]any) map[string]any {
	return merged(map[string]any{
		"index": index, "name": "phone", "autoneg": true, "dot1x_ctrl": "mac_based", "dot1x_idle_timeout": "5m0s",
		"egress_rate_limit_kbps": 5000, "egress_rate_limit_kbps_enabled": true,
		"excluded_networkconf_ids": []any{deviceVoice, deviceNetwork}, "fec_mode": "rs-fec", "flow_control_enabled": true,
		"forward": "customize", "full_duplex": true, "isolation": true, "lldpmed_enabled": true, "lldpmed_notify_enabled": true,
		"multicast_router_networkconf_ids": []any{deviceNetwork}, "native_networkconf_id": deviceNetwork, "op_mode": "switch",
		"poe_mode": "auto", "port_keepalive_enabled": true, "port_profile_id": "6b088ab956be2b5725b73bb1",
		"port_security_enabled": true, "port_security_mac_address": []any{"00:11:22:33:44:55", "00:11:22:33:44:66"},
		"priority_queue1_level": 10, "priority_queue2_level": 20, "priority_queue3_level": 30, "priority_queue4_level": 40,
		"setting_preference": "manual", "speed": 1000,
		"stormctrl_type": "level", "stormctrl_bcast_enabled": true, "stormctrl_bcast_level": 11,
		"stormctrl_mcast_enabled": true, "stormctrl_mcast_level": 12, "stormctrl_ucast_enabled": true, "stormctrl_ucast_level": 13,
		"stp_port_mode": true, "tagged_vlan_mgmt": "custom", "voice_networkconf_id": deviceVoice,
	}, extra)
}

func deviceDeclaring(blocks ...any) map[string]any {
	return deviceWith(map[string]any{"port_override": blocks})
}

func devicePortSteps() []wireStep {
	return []wireStep{
		{"create with one of three stored ports", deviceDeclaring(portBlock(1, "uplink2"))},
		{"every member of a port the device has no override for", deviceDeclaring(portBlock(1, "uplink2"), devicePortFull(4, nil))},
		{"every zero", deviceDeclaring(portBlock(1, "uplink2"), devicePortFull(4, map[string]any{
			"name": "", "autoneg": false, "dot1x_idle_timeout": "0s", "egress_rate_limit_kbps": 0, "egress_rate_limit_kbps_enabled": false,
			"excluded_networkconf_ids": []any{}, "flow_control_enabled": false, "full_duplex": false, "isolation": false,
			"lldpmed_enabled": false, "lldpmed_notify_enabled": false, "multicast_router_networkconf_ids": []any{},
			"native_networkconf_id": "", "port_keepalive_enabled": false, "port_security_enabled": false,
			"port_security_mac_address": []any{}, "priority_queue1_level": 0, "priority_queue2_level": 0,
			"priority_queue3_level": 0, "priority_queue4_level": 0, "stormctrl_bcast_enabled": false, "stormctrl_bcast_level": 0,
			"stormctrl_mcast_enabled": false, "stormctrl_mcast_level": 0, "stormctrl_ucast_enabled": false,
			"stormctrl_ucast_level": 0, "stp_port_mode": false, "voice_networkconf_id": "",
		}))},
		{"other ports untouched after one block goes", deviceDeclaring(portBlock(1, "uplink2"))},
		{"no block", deviceWith(map[string]any{"name": "core"})},
	}
}

func devicePortShapeSteps() []wireStep {
	with := func(index int, name string, extra map[string]any) map[string]any {
		return merged(portBlock(index, name), extra)
	}
	return []wireStep{
		{"create with ports that name different members", deviceDeclaring(
			with(1, "uplink", map[string]any{"op_mode": "aggregate", "aggregate_members": []any{1, 2}}),
			with(5, "mirror", map[string]any{"op_mode": "mirror", "mirror_port_idx": 7}),
			map[string]any{"index": 6, "isolation": true},
		)},
		{"other members", deviceDeclaring(
			with(1, "uplink", map[string]any{"op_mode": "routed"}),
			with(5, "mirror", map[string]any{"op_mode": "routed_aggregate", "aggregate_members": []any{5}}),
			map[string]any{"index": 6, "autoneg": false},
		)},
		{"back to a switch port", deviceDeclaring(with(1, "uplink", nil), with(5, "mirror", map[string]any{"op_mode": "switch"}))},
		{"storm control by rate, then a rate of zero elsewhere", deviceDeclaring(
			map[string]any{
				"index": 2, "stormctrl_type": "rate", "stormctrl_bcast_rate": 100, "stormctrl_mcast_rate": 200, "stormctrl_ucast_rate": 300,
			},
			map[string]any{"index": 3, "stormctrl_bcast_rate": 0, "stormctrl_mcast_rate": 0, "stormctrl_ucast_rate": 0},
		)},
		{"a block that names only its port", deviceDeclaring(map[string]any{"index": 3})},
		{"no aggregate member", deviceDeclaring(map[string]any{"index": 1, "aggregate_members": []any{}})},
	}
}

func deviceImportedPortSteps() []wireStep {
	with := func(index int, name string, extra map[string]any) map[string]any {
		return merged(portBlock(index, name), extra)
	}
	return []wireStep{
		{"declare one of three stored ports", deviceDeclaring(portBlock(1, "uplink2"))},
		{"zero values, sets and a new port", deviceDeclaring(
			with(1, "uplink2", map[string]any{
				"autoneg": false, "isolation": true, "priority_queue1_level": 0, "op_mode": "switch",
				"dot1x_idle_timeout": "5m0s", "excluded_networkconf_ids": []any{deviceNetwork},
			}),
			with(4, "new", map[string]any{"speed": 1000, "full_duplex": true}),
		)},
		{"a non-default op_mode with its members", deviceDeclaring(
			with(1, "uplink2", map[string]any{"op_mode": "aggregate", "aggregate_members": []any{1, 2}}))},
		{"a block that names only its port", deviceDeclaring(map[string]any{"index": 3})},
		{"the same settings again with a new device name", merged(deviceDeclaring(map[string]any{"index": 3}), map[string]any{"name": "renamed"})},
	}
}

func deviceRadios(radios ...any) map[string]any {
	return deviceWith(map[string]any{"radio_table": radios})
}

func deviceRadioFull(extra map[string]any) map[string]any {
	return merged(map[string]any{
		"name": "wifi0", "radio": "ng", "channel": "6", "ht": 40, "tx_power": "12", "tx_power_mode": "custom",
		"antenna_gain": 6, "antenna_id": 1, "dfs": true, "hard_noise_floor_enabled": true, "loadbalance_enabled": true,
		"maxsta": 60, "min_rssi_enabled": true, "min_rssi": -75, "sens_level_enabled": true, "sens_level": -80, "vwire_enabled": true,
	}, extra)
}

func deviceRadioSteps() []wireStep {
	return []wireStep{
		{"create with one member of one radio", deviceRadios(map[string]any{"name": "wifi0", "channel": "1"})},
		{"every member", deviceRadios(deviceRadioFull(nil))},
		{"every zero, floors left behind", deviceRadios(deviceRadioFull(map[string]any{
			"antenna_gain": 0, "antenna_id": 0, "dfs": false, "hard_noise_floor_enabled": false, "loadbalance_enabled": false,
			"min_rssi_enabled": false, "min_rssi": nil, "sens_level_enabled": false, "sens_level": nil, "vwire_enabled": false,
		}))},
		{"radios that name the same members", deviceRadios(
			map[string]any{"name": "wifi0", "channel": "11", "ht": 20}, map[string]any{"name": "wifi1", "channel": "44", "ht": 40})},
		{"radios that name different members", deviceRadios(
			map[string]any{"name": "wifi0", "channel": "11"},
			map[string]any{"name": "wifi1", "tx_power_mode": "low"},
			map[string]any{"name": "wifi2", "channel": "69"})},
		{"one radio less", deviceRadios(map[string]any{"name": "wifi1", "tx_power_mode": "low"})},
		{"a radio that names no member", merged(deviceRadios(map[string]any{"name": "wifi1"}), map[string]any{"name": "hall"})},
		{"no radio", deviceWith(map[string]any{"name": "attic"})},
	}
}

func deviceScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"device":             {steps: deviceSteps()},
		"device_create_full": {steps: []wireStep{{"create", deviceFull()}}},
		"device_blocks":      {steps: deviceBlockSteps()},
	}
}

func devicePortScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"device_ports":       {steps: devicePortSteps()},
		"device_port_shapes": {steps: devicePortShapeSteps()},
	}
}

func deviceRadioScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"device_radios": {steps: deviceRadioSteps()},
		"device_radios_empty": {steps: []wireStep{
			{"create with an empty list", deviceRadios()},
		}},
	}
}

func deviceSiteScenarios() map[string]wireScenario {
	return map[string]wireScenario{"device_site": {steps: []wireStep{
		{"create in another site", merged(deviceDeclaring(portBlock(1, "uplink")), map[string]any{"site": "branch"})},
		{"change one attribute", merged(deviceDeclaring(portBlock(1, "uplink")), map[string]any{"site": "branch", "locked": true})},
	}}}
}

func TestDeviceWire(t *testing.T) {
	runWireScenarios(t, "unifi_device", deviceSwitch, deviceScenarios())
	runWireScenarios(t, "unifi_device", deviceSwitchWithPorts, devicePortScenarios())
	runWireScenarios(t, "unifi_device", taggedCollections, deviceVLANScenarios())
	runWireScenarios(t, "unifi_device", deviceAP, deviceRadioScenarios())
	runWireScenarios(t, "unifi_device", func() []*wireCollection { return deviceStored("branch", nil) }, deviceSiteScenarios())
	runWireScenarios(t, "unifi_device", deviceUnadopted, map[string]wireScenario{"device_adopt": {steps: []wireStep{
		{"create adopts the device", deviceWith(map[string]any{"mac": "00-15-6D-00-00-03", "name": "switch", "port_override": []any{portBlock(1, "uplink")}})},
		{"change one attribute", deviceWith(map[string]any{"mac": "00-15-6D-00-00-03", "name": "core", "port_override": []any{portBlock(1, "uplink")}})},
	}}})
	t.Run("device_ports_imported", func(t *testing.T) {
		c := newWireController(t, deviceSwitchWithPorts()...)
		r := newWireResource(t, c.url, "unifi_device")
		r.importID(t, deviceID)
		requireWire(t, "device_ports_imported", c, r, deviceImportedPortSteps())
	})
}

func TestDeviceWireCoverage(t *testing.T) {
	scenarios := deviceScenarios()
	for _, more := range []map[string]wireScenario{
		devicePortScenarios(), deviceVLANScenarios(), deviceRadioScenarios(), deviceSiteScenarios(),
	} {
		maps.Copy(scenarios, more)
	}
	requireWireCoverage(t, "unifi_device", map[string]string{
		`outlet_overrides.index=0`: "outlets count from one",
		`site=""`:                  "an empty site is the provider's own site, as if unset",
	}, scenarios)
}

func TestDevicePortTraps(t *testing.T) {
	full := devicePortFull(1, nil)
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	traps := map[string]wireTrap{
		"block removed": {"", pair(deviceDeclaring(portBlock(1, "a"), portBlock(2, "b")), deviceDeclaring(portBlock(1, "a")))},
		"mode back to switch": {"", pair(
			deviceDeclaring(map[string]any{"index": 1, "op_mode": "routed"}), deviceDeclaring(map[string]any{"index": 1, "op_mode": "switch"}))},
		"every member but the name removed": {"", pair(deviceDeclaring(full), deviceDeclaring(map[string]any{"index": 1, "name": "phone"}))},
		"every block removed":               {"", pair(deviceDeclaring(portBlock(1, "a")), deviceWith(nil))},
		"a new port that sets nothing":      {"", pair(deviceDeclaring(map[string]any{"index": 7}), deviceDeclaring(map[string]any{"index": 7}, map[string]any{"index": 8, "op_mode": "switch"}))},
		"levels to rates": {"", pair(deviceDeclaring(full), deviceDeclaring(map[string]any{
			"index": 1, "stormctrl_type": "rate", "stormctrl_bcast_rate": 100,
		}))},
	}
	for _, member := range []string{"name", "native_networkconf_id", "voice_networkconf_id"} {
		traps[member+" emptied"] = wireTrap{"", pair(deviceDeclaring(full), deviceDeclaring(merged(full, map[string]any{member: ""})))}
	}
	runWireTraps(t, "unifi_device", deviceSwitchWithPorts, traps)
}

func TestDeviceTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	full := deviceFull()
	traps := map[string]wireTrap{
		"outlets emptied":            {"", pair(full, merged(full, map[string]any{"outlet_overrides": []any{}}))},
		"password emptied":           {"", pair(full, merged(full, map[string]any{"x_baresip_password": ""}))},
		"outlet name empty":          {"", pair(deviceWith(nil), deviceWith(map[string]any{"outlet_overrides": []any{deviceOutlet(1, "", true)}}))},
		"bonding on DHCP":            {"", pair(deviceWith(nil), deviceWith(map[string]any{"config_network": map[string]any{"bonding_enabled": true}}))},
		"outlet without relay_state": {"", pair(deviceWith(nil), deviceWith(map[string]any{"outlet_overrides": []any{map[string]any{"index": 1, "name": "modem"}}}))},
		"empty network":              {"", pair(deviceWith(nil), deviceWith(map[string]any{"config_network": map[string]any{}}))},
		"DNS server emptied":         {"", pair(full, merged(full, map[string]any{"config_network": map[string]any{"type": "static", "ip": "10.0.0.5", "dns1": ""}}))},
		"MAC in capitals":            {"", pair(deviceWith(map[string]any{"mac": "00-15-6D-00-00-03"}), map[string]any{"mac": "00-15-6D-00-00-03", "name": "core"})},
		"MAC respelled":              {"", pair(deviceWith(nil), map[string]any{"mac": "00-15-6D-00-00-03"})},
	}
	for _, attribute := range slices.Sorted(maps.Keys(full)) {
		if attribute != "mac" {
			traps[attribute+" removed"] = wireTrap{"", pair(full, merged(full, map[string]any{attribute: nil}))}
		}
	}
	runWireTraps(t, "unifi_device", deviceSwitch, traps)
}

func TestDeviceRadioTraps(t *testing.T) {
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	full := deviceRadioFull(nil)
	narrow := func(ht int) []map[string]any {
		return pair(deviceWith(nil), deviceRadios(map[string]any{"name": "wifi0", "ht": ht}))
	}
	traps := map[string]wireTrap{
		"width 1": {"", narrow(1)}, "width 2": {"", narrow(2)},
		"width 4": {"", narrow(4)}, "width 8": {"", narrow(8)},
		"min_rssi of a radio with it off": {"", pair(deviceWith(nil), deviceRadios(map[string]any{
			"name": "wifi0", "min_rssi_enabled": false, "min_rssi": -75,
		}))},
		"min_rssi without its switch": {"", pair(deviceWith(nil), deviceRadios(map[string]any{"name": "wifi0", "min_rssi": -75}))},
		"sens_level of a radio with it off": {"", pair(deviceWith(nil), deviceRadios(map[string]any{
			"name": "wifi0", "sens_level_enabled": false, "sens_level": -80,
		}))},
		"dfs the controller overrules": {"", pair(deviceWith(nil), deviceRadios(map[string]any{"name": "wifi1", "dfs": false}))},
		"radio the device lacks":       {"", pair(deviceWith(nil), deviceRadios(map[string]any{"name": "wifi9", "channel": "6"}))},
		"radio removed":                {"", pair(deviceRadios(full, map[string]any{"name": "wifi1", "channel": "44"}), deviceRadios(full))},
		"radios reordered":             {"", pair(deviceRadios(full, map[string]any{"name": "wifi1", "channel": "44"}), deviceRadios(map[string]any{"name": "wifi1", "channel": "44"}, full))},
		"table removed":                {"", pair(deviceRadios(full), deviceWith(nil))},
		"table emptied":                {"", pair(deviceRadios(full), deviceRadios())},
	}
	for _, member := range slices.Sorted(maps.Keys(full)) {
		if member != "name" {
			traps[member+" removed"] = wireTrap{"", pair(deviceRadios(full), deviceRadios(merged(full, map[string]any{member: nil})))}
		}
	}
	runWireTraps(t, "unifi_device", deviceAP, traps)
}

// Outlet 1 being on says nothing about outlet 2.
func TestDeviceOutletKeepsItsOwnRelay(t *testing.T) {
	outlets := func(outlet map[string]any) map[string]any {
		return deviceWith(map[string]any{"outlet_overrides": []any{outlet}})
	}
	col, _, r := wireFixture{"unifi_device", deviceSwitch, outlets(deviceOutlet(1, "modem", true))}.apply(t)
	r.apply(t, outlets(map[string]any{"index": 2, "name": "heater"}))
	stored, _ := col.docs[0]["outlet_overrides"].([]any)
	for _, element := range stored {
		if outlet, _ := element.(map[string]any); outlet["index"] == float64(2) && outlet["relay_state"] == true {
			t.Errorf("the update turned outlet 2 on: %v", outlet)
		}
	}
}

// Outlet 2 is on the PDU, off, and in no configuration.
func TestDeviceOutletsMergeByIndex(t *testing.T) {
	other := map[string]any{"index": 2.0, "name": "router", "relay_state": false, "future_key": "kept"}
	pdu := func() []*wireCollection {
		return deviceStored("default", map[string]any{"outlet_overrides": []any{
			map[string]any{"index": 1.0, "relay_state": true}, other,
		}})
	}
	outlets := func(outlets ...any) map[string]any {
		return deviceWith(map[string]any{"outlet_overrides": outlets})
	}
	one := map[string]any{"index": 1, "name": "modem", "relay_state": false}
	stored := map[string]any{"index": 1.0, "name": "modem", "relay_state": false}
	three := map[string]any{"index": 3, "name": "lamp"}
	for name, start := range map[string]func(r *wireResource){
		"created": func(*wireResource) {}, "imported": func(r *wireResource) { r.importID(t, deviceID) },
	} {
		t.Run(name, func(t *testing.T) {
			collections := pdu()
			r := newWireResource(t, newWireController(t, collections...).url, "unifi_device")
			device := collections[0].docs[0]
			requireStored := func(want ...any) {
				t.Helper()
				if !reflect.DeepEqual(device["outlet_overrides"], want) {
					t.Errorf("the device holds %v, want %v", device["outlet_overrides"], want)
				}
			}
			start(r)
			r.apply(t, outlets(one, three))
			requireStored(stored, other, map[string]any{"index": 3.0, "name": "lamp"})
			r.requireNoChanges(t, outlets(one, three))
			r.apply(t, outlets(one))
			requireStored(stored, other, map[string]any{"index": 3.0})

			device["outlet_overrides"] = []any{other}
			r.refresh(t)
			requireChangeOf(t, r.changes(t, outlets(one)), "outlet_overrides")
			r.apply(t, outlets(one))
			requireStored(other, stored)

			requireChangeOf(t, r.changes(t, deviceWith(nil)), "outlet_overrides")
			r.apply(t, deviceWith(nil))
			var held []tftypes.Value
			if err := r.attr(t, "outlet_overrides").As(&held); err != nil || len(held) != 2 {
				t.Errorf("state holds the outlets %v after the reset, want both", held)
			}
			for _, outlet := range held {
				if name := members(t, outlet)["name"]; name.Equal(tftypes.NewValue(tftypes.String, "modem")) {
					t.Errorf("state still names a reset outlet: %v", outlet)
				}
			}
			reset := map[string]any{"index": 1.0, "relay_state": false} // and still off
			requireStored(other, reset)
			r.requireNoChanges(t, deviceWith(nil))
			r.apply(t, deviceWith(map[string]any{"name": "rack"}))
			requireStored(other, reset)
		})
	}
}

// Blocks that cannot be told apart, or that name no radio, fail the plan.
func TestDeviceAmbiguousBlocksAreRefused(t *testing.T) {
	r := newWireResource(t, newWireController(t).url, "unifi_device")
	for want, config := range map[string]map[string]any{
		"index = 2":            deviceDeclaring(portBlock(2, "first"), portBlock(2, "second")),
		"index = 3":            deviceWith(map[string]any{"outlet_overrides": []any{deviceOutlet(3, "first", true), deviceOutlet(3, "second", true)}}),
		`name = "wifi0"`:       deviceRadios(map[string]any{"name": "wifi0", "channel": "1"}, map[string]any{"name": "wifi0", "ht": 20}),
		"Radio Without A Name": deviceRadios(map[string]any{"radio": "ng", "channel": "6"}),
	} {
		valid, err := r.server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: r.typeName, Config: dynamicValue(t, r.typ, r.config(t, config)),
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := protoErrorText(valid.Diagnostics); !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestDeviceRefusals(t *testing.T) {
	soon := map[string]any{"create": "1s"}
	refusing := func(collections []*wireCollection, at int, key string) []*wireCollection {
		collections[at].refuse = func(_ string, body map[string]any) string {
			if body[key] == nil {
				return ""
			}
			return "api.err.InvalidPayload"
		}
		return collections
	}
	silent := deviceUnadopted()
	silent[1].store = nil
	for want, refusal := range map[string]struct {
		collections []*wireCollection
		config      map[string]any
		writes      int
	}{
		"no MAC address specified":                 {deviceSwitch(), map[string]any{"name": "core"}, 0},
		"must be adopted before":                   {deviceUnadopted(), deviceWith(map[string]any{"allow_adoption": false}), 0},
		"could not read the device":                {deviceSwitch(), map[string]any{"mac": "00:15:6d:00:00:99", "timeouts": soon}, 0},
		"could not adopt the device":               {refusing(deviceUnadopted(), 1, "cmd"), deviceWith(nil), 1},
		"could not wait for the device's adoption": {silent, deviceWith(map[string]any{"timeouts": soon}), 1},
		"could not update the port overrides":      {refusing(deviceSwitch(), 0, "port_overrides"), deviceDeclaring(portBlock(1, "uplink")), 1},
		"could not update the radio table": {
			refusing(deviceAP(), 0, "radio_table"), deviceRadios(map[string]any{"name": "wifi0", "channel": "1"}), 1,
		},
	} {
		c := newWireController(t, refusal.collections...)
		r := newWireResource(t, c.url, "unifi_device")
		diags, _ := r.tryApply(t, r.config(t, refusal.config))
		if got := protoErrorText(diags); !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
		if writes := c.takeWrites(); len(writes) != refusal.writes {
			t.Errorf("%s: sent %v", want, writes)
		}
	}
}

func TestDeviceDestroyWire(t *testing.T) {
	fixture := func(forget bool) wireFixture {
		return wireFixture{"unifi_device", deviceSwitch, deviceWith(map[string]any{"forget_on_destroy": forget})}
	}
	_, c, r := fixture(true).apply(t)
	r.destroy(t)
	want := []wireRequest{{Method: "POST", Path: "/api/s/default/cmd/sitemgr", Body: map[string]any{
		"cmd": "delete-device", "macs": []any{deviceMAC},
	}}}
	if writes := c.takeWrites(); !reflect.DeepEqual(writes, want) {
		t.Errorf("the destroy sent %v, want %v", writes, want)
	}
	_, c, r = fixture(false).apply(t)
	r.destroy(t)
	if writes := c.takeWrites(); len(writes) != 0 {
		t.Errorf("forget_on_destroy = false still sent %v", writes)
	}
}

// Nobody who imports a device has yet said that a destroy may forget it.
func TestDeviceDestroyAfterImport(t *testing.T) {
	c := newWireController(t, deviceSwitch()...)
	r := newWireResource(t, c.url, "unifi_device")
	r.importID(t, deviceID)
	r.destroy(t)
	if writes := c.takeWrites(); len(writes) != 0 {
		t.Errorf("destroying an imported device sent %v", writes)
	}
	r.importID(t, deviceID)
	r.apply(t, deviceWith(nil))
	r.requireAttr(t, "forget_on_destroy", true)
}

// requireDeviceImport is requireImport for a device, whose first plan has to
// record that a destroy may forget it.
func (f wireFixture) requireDeviceImport(t *testing.T, handle string) {
	t.Helper()
	_, c, _ := f.apply(t)
	r := newWireResource(t, c.url, f.typeName)
	r.importID(t, handle)
	r.requireOnlyForgetChanges(t, f.config)
	r.apply(t, f.config)
	r.requireNoChanges(t, f.config)
}

func (r *wireResource) requireOnlyForgetChanges(t *testing.T, config map[string]any) {
	t.Helper()
	changes := r.changes(t, config)
	if requireChangeOf(t, changes, "forget_on_destroy"); len(changes) != 1 {
		t.Errorf("the plan after an import changes %v", changes)
	}
}

func TestDeviceFullImport(t *testing.T) {
	for _, handle := range []string{deviceID, deviceMAC, "default:" + deviceMAC, "default:" + deviceID} {
		t.Run(handle, func(t *testing.T) {
			wireFixture{"unifi_device", deviceSwitchWithPorts, deviceDeclaring(portBlock(1, "uplink"), portBlock(2, "printer"), portBlock(3, "other"))}.
				requireDeviceImport(t, handle)
		})
	}
	t.Run("every attribute", func(t *testing.T) {
		wireFixture{"unifi_device", deviceSwitch, deviceFull()}.requireDeviceImport(t, deviceID)
	})
}

func TestDeviceRadioImport(t *testing.T) {
	for _, config := range []map[string]any{
		deviceRadios(map[string]any{"name": "wifi0", "channel": "auto"}),
		deviceRadios(map[string]any{"name": "wifi2", "ht": 160}, map[string]any{"name": "wifi1", "channel": "36"}),
		deviceWith(nil),
	} {
		device := wireFixture{"unifi_device", deviceAP, config}
		device.requireDeviceImport(t, deviceID)
	}
}

// An import lists every radio, and a change to one still reaches only that one.
func TestDeviceRadioChangeAfterImport(t *testing.T) {
	c := newWireController(t, deviceAP()...)
	r := newWireResource(t, c.url, "unifi_device")
	r.importID(t, deviceID)
	r.apply(t, deviceRadios(map[string]any{"name": "wifi1", "channel": "44"}))
	want := map[string]any{"_id": deviceID, "radio_table": []any{map[string]any{"name": "wifi1", "channel": "44"}}}
	if writes := c.takeWrites(); len(writes) == 0 || !reflect.DeepEqual(writes[0].Body, want) {
		t.Errorf("sent %v, want %v first", writes, want)
	}
	r.requireNoChanges(t, deviceRadios(map[string]any{"name": "wifi1", "channel": "44"}))
}

func devicePortsStored(col *wireCollection) map[int]string {
	names := map[int]string{}
	stored, _ := col.docs[0]["port_overrides"].([]any)
	for _, element := range stored {
		port, _ := element.(map[string]any)
		index, ok := port["port_idx"].(float64)
		if seeded, isInt := port["port_idx"].(int); isInt {
			index, ok = float64(seeded), true
		}
		if name, _ := port["name"].(string); ok {
			names[int(index)] = name
		}
	}
	return names
}

func requirePortsStored(t *testing.T, col *wireCollection, want map[int]string) {
	t.Helper()
	if got := devicePortsStored(col); !maps.Equal(got, want) {
		t.Errorf("the device holds %v, want %v", got, want)
	}
}

// Port 3 is on the device and in no configuration.
func TestDeviceRemovedPortBlockRemovesTheOverride(t *testing.T) {
	col, _, r := wireFixture{"unifi_device", deviceSwitchWithPorts, deviceDeclaring(portBlock(1, "a"), portBlock(2, "b"))}.apply(t)
	r.apply(t, deviceDeclaring(portBlock(1, "a")))
	requirePortsStored(t, col, map[int]string{1: "a", 3: "other"})
	r.requireNoChanges(t, deviceDeclaring(portBlock(1, "a")))
	r.apply(t, deviceWith(nil))
	requirePortsStored(t, col, map[int]string{3: "other"})
}

// Network 11 keeps what it has when it is sent an empty list.
func TestDeviceLastPortBlockRemoved(t *testing.T) {
	collections := deviceSwitch()
	collections[0].store = func(body map[string]any) {
		if ports, ok := body["port_overrides"].([]any); ok && len(ports) == 0 {
			delete(body, "port_overrides")
		}
	}
	c := newWireController(t, collections...)
	r := newWireResource(t, c.url, "unifi_device")
	r.apply(t, deviceDeclaring(portBlock(4, "a")))
	r.apply(t, deviceWith(nil))
	requirePortsStored(t, collections[0], map[int]string{4: ""})
	r.requireNoChanges(t, deviceWith(nil))
}

// An import puts ports in state that no configuration has named. Only an apply
// that declares a port makes it ours to remove.
func TestDeviceImportedPortsStayUntilApplied(t *testing.T) {
	all := []any{portBlock(1, "uplink"), portBlock(2, "printer"), portBlock(3, "other")}
	stored := map[int]string{1: "uplink", 2: "printer", 3: "other"}
	imported := func(t *testing.T) (*wireCollection, *wireResource) {
		collections := deviceSwitchWithPorts()
		r := newWireResource(t, newWireController(t, collections...).url, "unifi_device")
		r.importID(t, deviceID)
		return collections[0], r
	}
	t.Run("never declared", func(t *testing.T) {
		col, r := imported(t)
		r.apply(t, deviceDeclaring(all[0]))
		requirePortsStored(t, col, stored)
		r.apply(t, deviceWith(nil))
		requirePortsStored(t, col, map[int]string{2: "printer", 3: "other"})
	})
	t.Run("declared by an apply", func(t *testing.T) {
		col, r := imported(t)
		r.apply(t, merged(deviceDeclaring(all...), map[string]any{"locked": true}))
		requirePortsStored(t, col, stored)
		held, _ := col.docs[0]["port_overrides"].([]any)
		col.docs[0]["port_overrides"] = append(slices.Clone(held), port(4, "from the UI"))
		r.refresh(t)
		r.apply(t, merged(deviceDeclaring(all[0], all[1]), map[string]any{"locked": true}))
		requirePortsStored(t, col, map[int]string{1: "uplink", 2: "printer", 4: "from the UI"})
	})
}

func TestDeviceUnmodelledKeysSurvive(t *testing.T) {
	config := merged(deviceDeclaring(portBlock(1, "uplink")), deviceRadios(map[string]any{"name": "wifi0", "channel": "1"}))
	collections := func() []*wireCollection {
		stored := deviceAP()
		stored[0].docs[0]["port_overrides"] = []any{merged(port(1, "uplink"), map[string]any{"future_key": "kept"})}
		return stored
	}
	device := wireFixture{"unifi_device", collections, config}
	device.requireUnmodelledKeySurvives(t, map[string]any{"locked": true})
	col, _, r := device.apply(t)
	r.apply(t, merged(deviceDeclaring(portBlock(1, "trunk")), deviceRadios(map[string]any{"name": "wifi0", "channel": "6"})))
	ports, _ := col.docs[0]["port_overrides"].([]any)
	if stored, _ := ports[0].(map[string]any); stored["future_key"] != "kept" || stored["name"] != "trunk" {
		t.Errorf("port_overrides = %v", ports)
	}
	radios, _ := col.docs[0]["radio_table"].([]any)
	if stored, _ := radios[0].(map[string]any); len(radios) != 3 || stored["nss"] != 2 || stored["channel"] != "6" {
		t.Errorf("radio_table = %v", radios)
	}
}

func TestDeviceDriftIsSeen(t *testing.T) {
	plain := wireFixture{"unifi_device", deviceSwitch, deviceFull()}
	for wire, drift := range map[string]struct {
		attribute string
		value     any
	}{
		"name": {"name", "other"}, "locked": {"locked", false}, "led_override": {"led_override", "off"},
		"stp_priority": {"stp_priority", 0}, "volume": {"volume", 41},
		"config_network":     {"ip", map[string]any{"type": "static", "ip": "10.0.0.6"}},
		"outlet_overrides":   {"relay_state", []any{map[string]any{"index": 1, "name": "modem", "relay_state": false}, map[string]any{"index": 2, "name": "lamp", "relay_state": true}}},
		"x_baresip_password": {"x_baresip_password", "changed"},
	} {
		plain.requireDriftSeen(t, drift.attribute, map[string]any{wire: drift.value})
	}
}

func TestDevicePortDriftIsSeen(t *testing.T) {
	for wire, value := range map[string]any{
		"name": "other", "autoneg": false, "speed": 10, "op_mode": "aggregate", "portconf_id": "6b088ab956be2b5725b73bb2",
		"dot1x_idle_timeout": 60, "excluded_networkconf_ids": []any{deviceNetwork},
		"port_security_mac_address": []any{"00:11:22:33:44:55"}, "stormctrl_bcast_level": 50,
		"multicast_router_networkconf_ids": []any{},
	} {
		col, _, r := wireFixture{"unifi_device", deviceSwitch, deviceDeclaring(devicePortFull(1, nil))}.apply(t)
		stored, _ := col.docs[0]["port_overrides"].([]any)[0].(map[string]any)
		stored[wire] = value
		requireChangeOf(t, r.changes(t, deviceDeclaring(devicePortFull(1, nil))), "port_override")
	}
}

// Switching something off is a setting too.
func TestDeviceOffPortOverrideDeletedOutsideIsSeen(t *testing.T) {
	for name, value := range map[string]any{"autoneg": false, "stormctrl_bcast_rate": 0} {
		config := deviceDeclaring(map[string]any{"index": 1, name: value})
		col, _, r := wireFixture{"unifi_device", deviceSwitch, config}.apply(t)
		r.requireNoChanges(t, config)
		col.docs[0]["port_overrides"] = []any{}
		requireChangeOf(t, r.changes(t, config), "port_override")
	}
}

func TestDevicePortOverrideDeletedOutsideIsSeen(t *testing.T) {
	config := deviceDeclaring(portBlock(1, "a"), portBlock(2, "b"))
	col, _, r := wireFixture{"unifi_device", deviceSwitchWithPorts, config}.apply(t)
	stored, _ := col.docs[0]["port_overrides"].([]any)
	col.docs[0]["port_overrides"] = stored[1:]
	requireChangeOf(t, r.changes(t, config), "port_override")
	r.apply(t, config)
	requirePortsStored(t, col, map[int]string{1: "a", 2: "b", 3: "other"})
	r.requireNoChanges(t, config)
}

// A controller that keeps none of the overrides is reported by the apply.
func TestDeviceUnstoredPortIsReported(t *testing.T) {
	collections := deviceSwitch()
	collections[0].store = func(body map[string]any) { delete(body, "port_overrides") }
	r := newWireResource(t, newWireController(t, collections...).url, "unifi_device")
	diags, problems := r.tryApply(t, r.config(t, deviceDeclaring(portBlock(1, "a"))))
	if protoErrorText(diags) != "" || len(problems) > 0 || !slices.ContainsFunc(diags, notStored) {
		t.Errorf("the create answers %v and %v, want one warning", diags, problems)
	}
	requireChangeOf(t, r.changes(t, deviceDeclaring(portBlock(1, "a"))), "port_override")
}

func TestDeviceRadioDriftIsSeen(t *testing.T) {
	config := deviceRadios(deviceRadioFull(nil))
	for wire, drift := range map[string]struct {
		attribute string
		value     any
	}{
		"channel": {"channel", "11"}, "ht": {"ht", 20}, "min_rssi_enabled": {"min_rssi_enabled", false}, "maxsta": {"maxsta", 10},
	} {
		col, _, r := wireFixture{"unifi_device", deviceAP, config}.apply(t)
		stored, _ := col.docs[0]["radio_table"].([]any)[0].(map[string]any)
		stored[wire] = drift.value
		requireChangeOf(t, r.changes(t, config), drift.attribute)
	}
}

func TestDeviceDroppedValueIsSeen(t *testing.T) {
	wireFixture{"unifi_device", deviceSwitch, deviceWith(map[string]any{"volume": 40})}.requireDroppedValueSeen(t, "volume", "volume")
}

// A view-only login is not shown the SIP password; state keeps it.
func TestDeviceWithheldPassword(t *testing.T) {
	config := deviceWith(map[string]any{"x_baresip_password": "example-password"})
	col, _, r := wireFixture{"unifi_device", deviceSwitch, config}.apply(t)
	col.answer = func(doc map[string]any) { delete(doc, "x_baresip_password") }
	r.requireNoChanges(t, config)
}

func TestDeviceIdleTimeout(t *testing.T) {
	stored := deviceSwitch()
	stored[0].docs[0]["lcm_idle_timeout"] = 300
	c := newWireController(t, stored...)
	r := newWireResource(t, c.url, "unifi_device")
	r.apply(t, deviceWith(nil))
	r.requireAttr(t, "lcm_idle_timeout", "5m0s")
	r.apply(t, deviceWith(map[string]any{"name": "core"}))
}

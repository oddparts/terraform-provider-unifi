package unifi

import (
	"reflect"
	"slices"
	"testing"
)

// requireUnreportedNotSent has the controller leave wires out of its answers or
// report them as null, as some hardware does, and wants an update that does not
// configure them to send none. In a radio it does that to vwire_enabled.
func requireUnreportedNotSent(
	t *testing.T, typeName string, collections func() []*wireCollection, first, second map[string]any, wires ...string,
) {
	t.Helper()
	for form, leaveOut := range map[string]func(holder map[string]any, wire string){
		"left out": func(holder map[string]any, wire string) { delete(holder, wire) },
		"null":     func(holder map[string]any, wire string) { holder[wire] = nil },
	} {
		t.Run(form, func(t *testing.T) {
			stored := collections()
			stored[0].answer = func(doc map[string]any) {
				for _, wire := range wires {
					leaveOut(doc, wire)
				}
				radios, _ := doc["radio_table"].([]any)
				radios = slices.Clone(radios)
				for i := range radios {
					radio, _ := radios[i].(map[string]any)
					radio = merged(radio, nil)
					leaveOut(radio, "vwire_enabled")
					radios[i] = radio
				}
				if radios != nil {
					doc["radio_table"] = radios
				}
			}
			c := newWireController(t, stored...)
			r := newWireResource(t, c.url, typeName)
			r.apply(t, first)
			r.requireNoChanges(t, first)
			c.takeWrites()
			r.apply(t, second)
			r.requireNoChanges(t, second)
			writes := c.takeWrites()
			if len(writes) == 0 {
				t.Error("the update wrote nothing")
			}
			for _, write := range writes {
				for _, wire := range wires {
					if value, sent := write.Body[wire]; sent {
						t.Errorf("the update sends %s = %v", wire, value)
					}
				}
				radios, _ := write.Body["radio_table"].([]any)
				for _, element := range radios {
					radio, _ := element.(map[string]any)
					if value, sent := radio["vwire_enabled"]; sent {
						t.Errorf("the update sends vwire_enabled = %v", value)
					}
				}
			}
		})
	}
}

func TestDeviceUnreportedMembersAreNotSent(t *testing.T) {
	radio := func(channel string) map[string]any {
		return deviceRadios(map[string]any{"name": "wifi0", "channel": channel})
	}
	requireUnreportedNotSent(t, "unifi_device", deviceAP,
		merged(radio("1"), map[string]any{"name": "hall"}), merged(radio("6"), map[string]any{"name": "attic"}),
		"mgmt_network_id", "bandsteering_mode", "switch_vlan_enabled", "mesh_sta_vap_enabled",
		"outlet_overrides", "x_baresip_password")
}

// The device reports a value for every attribute, outlets among them, and the
// configuration names only one.
func TestDeviceUpdateSendsOnlyWhatIsConfigured(t *testing.T) {
	reported := merged(deviceFull(), map[string]any{"lcm_idle_timeout": 300})
	delete(reported, "allow_adoption")
	delete(reported, "forget_on_destroy")
	c := newWireController(t, deviceStored("default", reported)...)
	r := newWireResource(t, c.url, "unifi_device")
	r.importID(t, deviceID)
	last := func(config map[string]any) map[string]any {
		t.Helper()
		c.takeWrites()
		r.apply(t, config)
		r.requireNoChanges(t, config)
		writes := c.takeWrites()
		if len(writes) != 1 {
			t.Fatalf("%d writes, want one", len(writes))
		}
		return writes[0].Body
	}
	for _, step := range []struct{ config, want map[string]any }{
		{map[string]any{"name": "hall"}, map[string]any{"name": "hall"}},
		{
			map[string]any{"outlet_overrides": []any{}, "x_baresip_password": ""},
			map[string]any{"outlet_overrides": []any{}, "x_baresip_password": ""},
		},
		{map[string]any{"name": "attic"}, map[string]any{"name": "attic"}},
	} {
		if got := last(deviceWith(step.config)); !reflect.DeepEqual(got, step.want) {
			t.Errorf("sent %v, want %v", got, step.want)
		}
	}
}

func TestWANUnsetDNSIsNotSent(t *testing.T) {
	for name, block := range map[string]map[string]any{
		"no block": {}, "a block without servers": {"dns": map[string]any{"preference": "auto"}},
	} {
		t.Run(name, func(t *testing.T) {
			requireUnreportedNotSent(t, "unifi_wan", wanCollections,
				wanWith(block), wanWith(merged(block, map[string]any{"name": "uplink"})),
				"wan_dns1", "wan_dns2", "wan_ipv6_dns1", "wan_ipv6_dns2")
		})
	}
}

package unifi

import (
	"maps"
	"reflect"
	"strings"
	"testing"
)

// at follows a dotted path into a stored document and returns the object that
// holds its last member, and that member's name.
func at(t *testing.T, doc map[string]any, path string) (map[string]any, string) {
	t.Helper()
	parts := strings.Split(path, ".")
	for _, name := range parts[:len(parts)-1] {
		inner, ok := doc[name].(map[string]any)
		if !ok {
			t.Fatalf("the stored object has no %s", path)
		}
		doc = inner
	}
	return doc, parts[len(parts)-1]
}

// Someone changes a setting in the UniFi UI after the plan. The apply writes
// what the plan changes and leaves theirs alone, configured or not.
func TestEditBetweenPlanAndApplySurvives(t *testing.T) {
	lan := merged(networkBase(), map[string]any{
		"dhcp_server": map[string]any{
			"enabled": true, "start": "10.20.0.6", "stop": "10.20.0.254", "leasetime": "24h", "dns_servers": []any{"10.0.0.53"},
		},
	})
	nested := func(config map[string]any, block string, extra map[string]any) map[string]any {
		inner, _ := config[block].(map[string]any)
		return merged(config, map[string]any{block: merged(inner, extra)})
	}
	for name, tc := range map[string]struct {
		typeName      string
		col           *wireCollection
		before, after map[string]any
		edits         map[string]any
	}{
		"WAN, another attribute": {
			"unifi_wan", networkCollection(), wanWith(wanFullBlocks()),
			merged(wanWith(wanFullBlocks()), map[string]any{"name": "uplink"}),
			map[string]any{"wan_vlan": 300, "wan_dns1": "10.9.9.9", "wan_smartq_up_rate": 1, "upnp_enabled": false},
		},
		"WAN, another member of the block": {
			"unifi_wan", networkCollection(), wanWith(wanFullBlocks()),
			nested(wanWith(wanFullBlocks()), "smartq", map[string]any{"down_rate": 1000}),
			map[string]any{"wan_smartq_up_rate": 1, "wan_dns1": "10.9.9.9"},
		},
		"LAN": {
			"unifi_network", networkCollection(), lan, nested(lan, "dhcp_server", map[string]any{"leasetime": "12h"}),
			map[string]any{"dhcpd_stop": "10.20.0.99", "dhcpd_dns_1": "10.9.9.9", "igmp_snooping": true, "mdns_enabled": true, "name": "renamed"},
		},
		"firewall policy, another endpoint": {
			"unifi_firewall_policy", firewallPolicyCollection(), firewallPolicyFull(),
			nested(firewallPolicyFull(), "destination", map[string]any{"port": "8443"}),
			map[string]any{"source.match_opposite_ips": false, "description": "theirs"},
		},
		"firewall policy, the same endpoint": {
			"unifi_firewall_policy", firewallPolicyCollection(), firewallPolicyFull(),
			nested(firewallPolicyFull(), "source", map[string]any{"port": "2048"}),
			map[string]any{"source.match_opposite_ips": false, "schedule.time_range_end": "18:00"},
		},
		"NAT": {
			"unifi_nat", natCollection(), natFull(),
			nested(natFull(), "source_filter", map[string]any{"port": "2048"}),
			map[string]any{"source_filter.invert_address": false, "destination_filter.port": "9443", "logging": false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newWireController(t, tc.col)
			r := newWireResource(t, c.url, tc.typeName)
			r.apply(t, tc.before)
			r.afterPlan = func() {
				for path, value := range tc.edits {
					setStored(t, tc.col.docs[0], strings.Split(path, "."), value)
				}
			}
			r.apply(t, tc.after)
			r.afterPlan = nil
			for path, want := range tc.edits {
				holder, member := at(t, tc.col.docs[0], path)
				if got := holder[member]; !settingSameJSON(t, got, want) {
					t.Errorf("%s = %v, want the %v set after the plan", path, got, want)
				}
			}
			if len(r.changes(t, tc.after)) == 0 {
				t.Error("the next plan does not show the edit")
			}
			r.apply(t, tc.after)
			r.requireNoChanges(t, tc.after)
		})
	}
}

func setStored(t *testing.T, doc map[string]any, path []string, value any) {
	t.Helper()
	if len(path) == 1 {
		doc[path[0]] = value
		return
	}
	inner, ok := doc[path[0]].(map[string]any)
	if !ok {
		t.Fatalf("the stored object has no %s", path[0])
	}
	inner = maps.Clone(inner)
	doc[path[0]] = inner
	setStored(t, inner, path[1:], value)
}

// A secret is sent when its version or its value changes, never along with
// something else.
func TestSecretChangedInTheUISurvives(t *testing.T) {
	for name, secret := range map[string]map[string]any{
		"plain":                       {"passphrase": "correct-horse"},
		"write-only":                  {"passphrase_wo": "correct-horse", "passphrase_wo_version": 1},
		"write-only, without version": {"passphrase_wo": "correct-horse"},
	} {
		t.Run(name, func(t *testing.T) {
			col := wlanCollection()
			c := newWireController(t, col, apGroupCollection())
			r := newWireResource(t, c.url, "unifi_wlan")
			config := merged(wlanBase(), secret)
			r.apply(t, config)
			r.afterPlan = func() { col.docs[0]["x_passphrase"] = "set-in-the-ui" }
			r.apply(t, merged(config, map[string]any{"hide_ssid": true}))
			if got := col.docs[0]["x_passphrase"]; got != "set-in-the-ui" {
				t.Error("an unrelated update put the old passphrase back")
			}
		})
	}
}

// An open network has no passphrase to keep, so protecting it sends one.
func TestProtectingAnOpenWLANSendsTheWriteOnlyPassphrase(t *testing.T) {
	col := wlanCollection()
	c := newWireController(t, col, apGroupCollection())
	r := newWireResource(t, c.url, "unifi_wlan")
	r.apply(t, merged(wlanBase(), map[string]any{"security": "open"}))
	r.apply(t, merged(wlanBase(), map[string]any{"passphrase_wo": "correct-horse"}))
	if !reflect.DeepEqual(col.docs[0]["x_passphrase"], "correct-horse") {
		t.Error("the passphrase was not sent")
	}
}

// The controller clears the second and third DHCP server of a guarded network
// when an update leaves them out, and the first when it names only those.
func TestGuardedNetworkKeepsItsServers(t *testing.T) {
	col := networkCollection()
	col.store = func(body map[string]any) {
		_, second := body["dhcpd_ip_2"]
		_, third := body["dhcpd_ip_3"]
		for slot, clears := range map[string]bool{"dhcpd_ip_1": second || third, "dhcpd_ip_2": true, "dhcpd_ip_3": true} {
			if _, sent := body[slot]; !sent && clears {
				body[slot] = ""
			}
		}
	}
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_network")
	config := merged(networkBase(), map[string]any{
		"dhcp_guarding": map[string]any{"enabled": true, "servers": []any{"10.20.0.2", "10.20.0.3"}},
	})
	r.apply(t, config)
	c.takeWrites()
	renamed := merged(config, map[string]any{"name": "renamed"})
	r.apply(t, renamed)
	body := c.takeWrites()[0].Body
	if len(body) != 3 || body["name"] != "renamed" || body["dhcpd_ip_1"] != "10.20.0.2" || body["dhcpd_ip_2"] != "10.20.0.3" {
		t.Errorf("the update sent %v, want the name and both servers", body)
	}
	r.refresh(t)
	r.requireNoChanges(t, renamed)
}

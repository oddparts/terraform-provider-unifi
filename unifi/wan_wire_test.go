package unifi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func wanCollections() []*wireCollection {
	return []*wireCollection{networkCollection(), {path: "/api/s/branch/rest/networkconf", v1: true}}
}

func wanWith(extra map[string]any) map[string]any {
	return merged(map[string]any{"name": "Internet 1"}, extra)
}

func wanFlatSteps() []wireStep {
	flat := map[string]any{
		"type": "dhcp", "type_v6": "dhcpv6", "networkgroup": "WAN2", "enabled": false, "report_wan_event": true,
		"setting_preference": "manual", "ipv6_setting_preference": "manual", "ip_aliases": []any{"10.99.0.2/24", "10.99.0.3/24"},
	}
	return []wireStep{
		{"create with only the required attributes", wanWith(nil)},
		{"change one attribute", wanWith(map[string]any{"name": "Internet"})},
		{"set the attributes outside the blocks", wanWith(flat)},
		{"every false and automatic value", wanWith(merged(flat, map[string]any{
			"report_wan_event": false, "setting_preference": "auto", "ipv6_setting_preference": "auto",
		}))},
		{"drop one alias and enable", wanWith(merged(flat, map[string]any{
			"enabled": true, "ip_aliases": []any{"10.99.0.3/24"},
		}))},
		{"empty the aliases", wanWith(merged(flat, map[string]any{"ip_aliases": []any{}}))},
		{"the members the SDK leaves out of a WAN", wanWith(map[string]any{
			"networkgroup": "WAN2", "mac_override_enabled": true, "single_network_lan": "net1",
		})},
		{"their false and empty values", wanWith(map[string]any{
			"networkgroup": "WAN2", "mac_override_enabled": false, "single_network_lan": "",
		})},
		{"set the SLA profile", wanWith(map[string]any{"networkgroup": "WAN2", "sla_profile_id": "sla1"})},
		{"change the SLA profile", wanWith(map[string]any{"networkgroup": "WAN2", "sla_profile_id": "sla2"})},
		{"remove the aliases", wanWith(map[string]any{"networkgroup": "WAN2", "name": "uplink-2"})},
	}
}

// wanTypeSteps walks every connection type the schema takes but static, which
// validation refuses.
func wanTypeSteps() []wireStep {
	steps := []wireStep{{"create disabled", wanWith(map[string]any{"type": "disabled", "type_v6": "disabled"})}}
	for _, v4 := range []string{
		"dhcp", "pppoe", "map-e,hubspoke", "map-e,jpix", "map-e,ntt", "dslite-over-pppoe",
		"ipip,asahi", "ipip,jpix", "ipip,multifeed", "ipip,ntt",
	} {
		steps = append(steps, wireStep{v4, wanWith(map[string]any{"type": v4})})
	}
	for _, v6 := range []string{"slaac", "dhcpv6", "static"} {
		steps = append(steps, wireStep{"dhcp and IPv6 " + v6, wanWith(map[string]any{"type": "dhcp", "type_v6": v6})})
	}
	return append(steps,
		wireStep{"dslite with a stated host", wanWith(map[string]any{
			"type": "dslite", "wan_dslite_remote_host": "aftr.example", "wan_dslite_remote_host_auto": false,
		})},
		wireStep{"dslite with a discovered host", wanWith(map[string]any{
			"type": "dslite", "wan_dslite_remote_host_auto": true,
		})},
		wireStep{"dslite with an empty host", wanWith(map[string]any{"type": "dslite", "wan_dslite_remote_host": ""})})
}

func wanFullBlocks() map[string]any {
	return map[string]any{
		"vlan":       map[string]any{"enabled": true, "id": 100},
		"egress_qos": map[string]any{"enabled": true, "priority": 3},
		"dns": map[string]any{
			"primary": "10.0.0.53", "secondary": "10.0.0.54", "ipv6_primary": "fd00::53", "ipv6_secondary": "fd00::54",
			"preference": "manual", "ipv6_preference": "manual",
		},
		"dhcp": map[string]any{"cos": 2, "options": []any{
			map[string]any{"option_number": 60, "value": "vendor"}, map[string]any{"option_number": 61, "value": "client"},
		}},
		"dhcpv6": map[string]any{
			"cos": 4, "pd_size": 56, "pd_size_auto": true, "wan_delegation_type": "pd",
			"options": []any{map[string]any{"option_number": 16, "value": "vendor"}},
		},
		"smartq":       map[string]any{"enabled": true, "up_rate": 50000, "down_rate": 500000},
		"upnp":         map[string]any{"enabled": true, "wan_interface": "WAN", "nat_pmp_enabled": true, "secure_mode": true},
		"load_balance": map[string]any{"type": "weighted", "weight": 50, "failover_priority": 2},
		"igmp_proxy":   map[string]any{"downstream": "all", "upstream": true},
		"provider_capabilities": map[string]any{
			"download_kilobits_per_second": 1000000, "upload_kilobits_per_second": 100000,
		},
	}
}

func wanBlockSteps() []wireStep {
	return []wireStep{
		{"create with every block", wanWith(wanFullBlocks())},
		{"change one member of each block", wanWith(merged(wanFullBlocks(), map[string]any{
			"vlan":       map[string]any{"enabled": true, "id": 200},
			"egress_qos": map[string]any{"enabled": true, "priority": 4},
			"dns": map[string]any{
				"primary": "10.0.0.63", "secondary": "10.0.0.54", "ipv6_primary": "fd00::53", "ipv6_secondary": "fd00::54",
				"preference": "auto", "ipv6_preference": "auto",
			},
			"dhcp": map[string]any{"cos": 3, "options": []any{map[string]any{"option_number": 61, "value": "client"}}},
			"dhcpv6": map[string]any{
				"cos": 5, "pd_size": 60, "pd_size_auto": false, "wan_delegation_type": "single_network",
				"options": []any{map[string]any{"option_number": 16, "value": "other"}},
			},
			"smartq":       map[string]any{"enabled": true, "up_rate": 60000, "down_rate": 500000},
			"upnp":         map[string]any{"enabled": true, "wan_interface": "WAN2", "nat_pmp_enabled": true, "secure_mode": true},
			"load_balance": map[string]any{"type": "failover-only", "weight": 50, "failover_priority": 3},
			"igmp_proxy":   map[string]any{"downstream": "some", "upstream": true},
			"provider_capabilities": map[string]any{
				"download_kilobits_per_second": 2000000, "upload_kilobits_per_second": 100000,
			},
		}))},
		{"every zero and false", wanWith(merged(wanFullBlocks(), map[string]any{
			"vlan":       map[string]any{"enabled": false, "id": 0},
			"egress_qos": map[string]any{"enabled": false},
			"dhcp":       map[string]any{"cos": 0, "options": []any{map[string]any{"option_number": 61, "value": ""}}},
			"dhcpv6": map[string]any{
				"cos": 0, "pd_size": 48, "pd_size_auto": false, "wan_delegation_type": "none",
				"options": []any{map[string]any{"option_number": 16, "value": ""}},
			},
			"smartq":       map[string]any{"enabled": false, "up_rate": 0, "down_rate": 0},
			"upnp":         map[string]any{"enabled": false, "wan_interface": "WAN", "nat_pmp_enabled": false, "secure_mode": false},
			"load_balance": map[string]any{"type": "failover-only"},
			"igmp_proxy":   map[string]any{"downstream": "none", "upstream": false},
			"provider_capabilities": map[string]any{
				"download_kilobits_per_second": 0, "upload_kilobits_per_second": 0,
			},
		}))},
		{"empty the DHCP options", wanWith(map[string]any{
			"dhcp": map[string]any{"options": []any{}}, "dhcpv6": map[string]any{"options": []any{}},
			"dns": wanFullBlocks()["dns"], "smartq": map[string]any{"enabled": false, "up_rate": 0, "down_rate": 0},
			"upnp": map[string]any{"wan_interface": "WAN"},
		})},
		{"remove every block", wanWith(map[string]any{"name": "uplink-2"})},
		{"empty strings", wanWith(map[string]any{
			"dns":  map[string]any{"primary": "10.0.0.53", "ipv6_primary": "", "ipv6_secondary": ""},
			"upnp": map[string]any{"wan_interface": ""},
		})},
	}
}

// wanSparseBlockSteps sets one member per block, so the members nobody set
// have to stay out of the request.
func wanSparseBlockSteps() []wireStep {
	return []wireStep{
		{"create with one member per block", wanWith(map[string]any{
			"vlan": map[string]any{"id": 100}, "egress_qos": map[string]any{"priority": 3},
			"dns": map[string]any{"primary": "10.0.0.53"}, "dhcp": map[string]any{"cos": 2},
			"dhcpv6": map[string]any{"pd_size": 56}, "smartq": map[string]any{"enabled": true},
			"upnp": map[string]any{"enabled": true}, "load_balance": map[string]any{"type": "failover-only"},
			"igmp_proxy":            map[string]any{"downstream": "all"},
			"provider_capabilities": map[string]any{"download_kilobits_per_second": 1000000},
		})},
		{"another member per block", wanWith(map[string]any{
			"vlan": map[string]any{"enabled": true}, "egress_qos": map[string]any{"enabled": true},
			"dns":    map[string]any{"secondary": "10.0.0.54", "primary": "10.0.0.53"},
			"dhcp":   map[string]any{"options": []any{map[string]any{"option_number": 60, "value": "vendor"}}},
			"dhcpv6": map[string]any{"wan_delegation_type": "pd"}, "smartq": map[string]any{"enabled": true, "up_rate": 1000},
			"upnp": map[string]any{"secure_mode": true}, "load_balance": map[string]any{"failover_priority": 2},
			"igmp_proxy":            map[string]any{"upstream": true},
			"provider_capabilities": map[string]any{"upload_kilobits_per_second": 1000},
		})},
		{"empty blocks", wanWith(map[string]any{
			"name": "uplink-2",
			"vlan": map[string]any{}, "egress_qos": map[string]any{}, "dns": map[string]any{"primary": "10.0.0.53", "secondary": "10.0.0.54"},
			"dhcp":   map[string]any{"options": []any{map[string]any{"option_number": 60, "value": "vendor"}}},
			"dhcpv6": map[string]any{}, "smartq": map[string]any{"up_rate": 1000}, "upnp": map[string]any{},
			"load_balance": map[string]any{}, "igmp_proxy": map[string]any{}, "provider_capabilities": map[string]any{},
		})},
	}
}

const wanKeepsInterface = "removing upnp.wan_interface is reported by name: nobody measured how to clear it"

func wanScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"wan":               {steps: wanFlatSteps()},
		"wan_types":         {steps: wanTypeSteps()},
		"wan_blocks":        {steps: wanBlockSteps()},
		"wan_sparse_blocks": {steps: wanSparseBlockSteps()},
		"wan_create_dropped": {steps: []wireStep{
			{"create with the members the SDK leaves out", wanWith(map[string]any{"mac_override_enabled": true, "single_network_lan": "net1"})},
		}},
		"wan_site": {steps: []wireStep{
			{"create in another site", wanWith(map[string]any{"site": "branch"})},
			{"change one attribute", wanWith(map[string]any{"site": "branch", "name": "Internet"})},
		}},
	}
}

func TestWANWire(t *testing.T) {
	runWireScenarios(t, "unifi_wan", wanCollections, wanScenarios())
}

func TestWANWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_wan", map[string]string{
		`site=""`: "an empty site is the provider's own site, as if unset",
	}, wanScenarios())
}

const (
	wanConflict = "api.err.WanConfigurationForNetworkGroupAlreadyExists"
	wanSecondID = "dddddddddddddddddddddd02"
)

// wanTakenCollection holds a LAN and two WANs somebody else configured, and
// refuses to create a third for either group.
func wanTakenCollection() *wireCollection {
	col := networkCollection()
	for i, group := range []string{"WAN", "WAN2"} {
		col.docs = append(col.docs, map[string]any{
			"_id": "dddddddddddddddddddddd0" + string(rune('1'+i)), "name": "Default " + group, "purpose": "wan",
			"wan_networkgroup": group, "attr_hidden_id": group, "attr_no_delete": true, "wan_type": "pppoe",
			"x_wan_password": "isp-secret", "wan_username": "isp-user", "wan_smartq_enabled": true,
			"wan_smartq_up_rate": 777, "wan_load_balance_type": "weighted", "wan_load_balance_weight": 30,
			"report_wan_event": true, "enabled": true, "future_key": "kept",
		})
	}
	col.docs = append(col.docs, map[string]any{
		"_id": "dddddddddddddddddddddd03", "name": "lan", "purpose": "corporate", "ip_subnet": "10.20.0.1/24",
	})
	col.refuse = func(method string, _ map[string]any) string {
		if method == http.MethodPost {
			return wanConflict
		}
		return ""
	}
	return col
}

// A create that meets an existing WAN takes it over, writing only what the
// configuration sets.
func TestWANAdoptWire(t *testing.T) {
	col := wanTakenCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan")
	second := map[string]any{"name": "Backup", "networkgroup": "WAN2"}
	requireWire(t, "wan_adopt", c, r, []wireStep{
		{"create over an existing WAN2", second},
		{"change one attribute", merged(second, map[string]any{"name": "Backup 2"})},
		{"set a block the WAN already had", merged(second, map[string]any{
			"smartq": map[string]any{"enabled": true, "up_rate": 1000},
		})},
	})
	doc := col.docs[1]
	for key, want := range map[string]any{
		"wan_type": "pppoe", "x_wan_password": "isp-secret", "wan_username": "isp-user",
		"wan_load_balance_type": "weighted", "wan_load_balance_weight": 30, "future_key": "kept", "report_wan_event": true,
	} {
		if fmt.Sprint(doc[key]) != fmt.Sprint(want) {
			t.Errorf("adopting left %s = %v, want %v", key, doc[key], want)
		}
	}
	if got := col.docs[0]["name"]; got != "Default WAN" {
		t.Errorf("adopting WAN2 renamed WAN to %v", got)
	}
	if text := protoWarningText(r.destroy(t)); !strings.Contains(text, "Released") || len(c.takeWrites()) != 0 {
		t.Errorf("destroying an adopted WAN says %q and must send nothing", text)
	}
}

func TestWANAdoptWithEveryBlockWire(t *testing.T) {
	c := newWireController(t, wanTakenCollection())
	r := newWireResource(t, c.url, "unifi_wan")
	requireWire(t, "wan_adopt_blocks", c, r, []wireStep{
		{"create over the primary WAN with every block", wanWith(merged(wanFullBlocks(), map[string]any{"type": "dhcp"}))},
	})
}

func TestWANAdoptFindsNothing(t *testing.T) {
	c := newWireController(t, wanTakenCollection())
	r := newWireResource(t, c.url, "unifi_wan")
	diags, _ := r.tryApply(t, r.config(t, map[string]any{"name": "Third", "networkgroup": "WAN3"}))
	if text := protoErrorText(diags); !strings.Contains(text, "WAN3") {
		t.Errorf("the create says %q, want the group it could not adopt", text)
	}
}

// Another refusal is reported and adopts nothing.
func TestWANRefusedCreate(t *testing.T) {
	col := wanTakenCollection()
	col.refuse = func(string, map[string]any) string { return "api.err.InvalidPayload" }
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan")
	diags, _ := r.tryApply(t, r.config(t, wanWith(nil)))
	if text := protoErrorText(diags); !strings.Contains(text, "InvalidPayload") {
		t.Errorf("the create says %q", text)
	}
	if writes := c.takeWrites(); len(writes) != 1 {
		t.Errorf("a refused create sent %d writes, want the POST alone", len(writes))
	}
}

func protoWarningText(diags []*tfprotov6.Diagnostic) string {
	var out strings.Builder
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityWarning {
			out.WriteString(d.Summary + ": " + d.Detail + "\n")
		}
	}
	return out.String()
}

// Network 11 refuses a WAN without a load balancing type, so the provider
// sends one when the configuration does not; adopting must not.
func TestWANLoadBalanceTypeOnNetwork11Wire(t *testing.T) {
	c := newWireController(t, networkCollection())
	c.version = "11.1.61"
	r := newWireResource(t, c.url, "unifi_wan")
	requireWire(t, "wan_network11", c, r, []wireStep{
		{"create without a load balancing type", wanWith(nil)},
		{"change one attribute", wanWith(map[string]any{"name": "Internet"})},
	})
	c = newWireController(t, networkCollection())
	c.version = "11.1.61"
	r = newWireResource(t, c.url, "unifi_wan")
	requireWire(t, "wan_network11_stated", c, r, []wireStep{
		{"create with one", wanWith(map[string]any{"load_balance": map[string]any{"type": "weighted", "weight": 50}})},
	})
	c = newWireController(t, wanTakenCollection())
	c.version = "11.1.61"
	r = newWireResource(t, c.url, "unifi_wan")
	requireWire(t, "wan_network11_adopt", c, r, []wireStep{{"create over an existing WAN", wanWith(nil)}})
}

func TestWANTraps(t *testing.T) {
	block := func(name string, value map[string]any) map[string]any { return wanWith(map[string]any{name: value}) }
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	runWireTraps(t, "unifi_wan", wanCollections, map[string]wireTrap{
		"ip_aliases removed": {"", pair(wanWith(map[string]any{"ip_aliases": []any{"10.99.0.2/24"}}), wanWith(nil))},
		"ip_aliases emptied": {"", pair(
			wanWith(map[string]any{"ip_aliases": []any{"10.99.0.2/24"}}), wanWith(map[string]any{"ip_aliases": []any{}}))},
		"dns member removed": {"", pair(
			block("dns", map[string]any{"primary": "10.0.0.53", "secondary": "10.0.0.54"}),
			block("dns", map[string]any{"primary": "10.0.0.53"}))},
		"smartq rate removed": {"", pair(
			block("smartq", map[string]any{"enabled": true, "up_rate": 1000}), block("smartq", map[string]any{"enabled": true}))},
		"upnp interface removed": {wanKeepsInterface, pair(
			block("upnp", map[string]any{"enabled": true, "wan_interface": "WAN"}), block("upnp", map[string]any{"enabled": true}))},
		"DHCP options removed": {"", pair(
			block("dhcp", map[string]any{"cos": 1, "options": []any{map[string]any{"option_number": 60, "value": "vendor"}}}),
			block("dhcp", map[string]any{"cos": 1}))},
		"DHCP options emptied": {"", pair(
			block("dhcp", map[string]any{"options": []any{map[string]any{"option_number": 60, "value": "vendor"}}}),
			block("dhcp", map[string]any{"options": []any{}}))},
		"DHCPv6 options emptied": {"", pair(
			block("dhcpv6", map[string]any{"options": []any{map[string]any{"option_number": 16, "value": "vendor"}}}),
			block("dhcpv6", map[string]any{"options": []any{}}))},
		"DHCPv6 options removed": {"", pair(
			block("dhcpv6", map[string]any{"cos": 1, "options": []any{map[string]any{"option_number": 16, "value": "vendor"}}}),
			block("dhcpv6", map[string]any{"cos": 1}))},
		"dns ipv6_primary emptied": {"", pair(
			block("dns", map[string]any{"ipv6_primary": "fd00::53"}), block("dns", map[string]any{"ipv6_primary": ""}))},
		"upnp interface emptied": {"", pair(
			block("upnp", map[string]any{"wan_interface": "WAN"}), block("upnp", map[string]any{"wan_interface": ""}))},
		"DS-Lite host emptied": {"", pair(
			wanWith(map[string]any{"type": "dslite", "wan_dslite_remote_host": "aftr.example"}),
			wanWith(map[string]any{"type": "dslite", "wan_dslite_remote_host": ""}))},
		"mac_override_enabled set": {"", []map[string]any{wanWith(map[string]any{"mac_override_enabled": true})}},
		"single_network_lan set":   {"", []map[string]any{wanWith(map[string]any{"single_network_lan": "net1"})}},
	})
}

func wanFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_wan", wanCollections, config}
}

func TestWANImportThenEmptyPlan(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"bare":        wanWith(map[string]any{"type": "dhcp"}),
		"every block": wanWith(merged(wanFullBlocks(), map[string]any{"ip_aliases": []any{"10.99.0.2/24"}})),
		"second WAN":  wanWith(map[string]any{"networkgroup": "WAN2"}),
	} {
		t.Run(name, func(t *testing.T) {
			for _, handle := range []string{networkID, "default:" + networkID, "Internet 1", "name=Internet 1"} {
				wanFixture(config).requireImport(t, handle)
			}
		})
	}
}

func TestWANUnmodelledKeySurvives(t *testing.T) {
	wanFixture(wanWith(nil)).requireUnmodelledKeySurvives(t, map[string]any{"name": "Internet"})
}

func TestWANDriftIsSeen(t *testing.T) {
	wan := wanFixture(wanWith(merged(wanFullBlocks(), map[string]any{"type": "dhcp", "sla_profile_id": "sla1"})))
	for attribute, change := range map[string]map[string]any{
		"type": {"wan_type": "pppoe"}, "vlan": {"wan_vlan": 7}, "dns": {"wan_dns1": "10.0.0.99"},
		"dhcp": {"wan_dhcp_cos": 6}, "dhcpv6": {"wan_dhcpv6_pd_size": 64}, "smartq": {"wan_smartq_enabled": false},
		"upnp": {"upnp_secure_mode": false}, "load_balance": {"wan_load_balance_weight": 99},
		"igmp_proxy": {"igmp_proxy_for": "none"}, "egress_qos": {"wan_egress_qos": 7},
		"provider_capabilities": {"wan_provider_capabilities": map[string]any{"download_kilobits_per_second": 5}},
		"sla_profile_id":        {"wan_sla": "sla2"},
	} {
		wan.requireDriftSeen(t, attribute, change)
	}
}

// The controller can give a WAN a profile itself and nobody measured how to
// clear one, so removing the attribute keeps it.
func TestWANRemovedSLAProfileIsKept(t *testing.T) {
	col, _, r := wanFixture(wanWith(map[string]any{"sla_profile_id": "sla1"})).apply(t)
	r.requireNoChanges(t, wanWith(nil))
	r.apply(t, wanWith(map[string]any{"name": "uplink"}))
	stored := col.docs[len(col.docs)-1]
	if got := stored["wan_sla"]; got != "sla1" {
		t.Errorf("wan_sla = %v after an update without the attribute, want it kept", got)
	}

	// The controller does this when the profile is deleted.
	delete(stored, "wan_sla")
	r.requireNoChanges(t, wanWith(map[string]any{"name": "uplink"}))
}

func TestWANDroppedValueIsSeen(t *testing.T) {
	wanFixture(wanWith(map[string]any{"type": "dhcp", "report_wan_event": true})).
		requireDroppedValueSeen(t, "report_wan_event", "report_wan_event")
}

// What a read leaves out keeps its value in state, block by block, and an
// interface without a group is the primary WAN.
func TestWANKeepsWhatIsNotReported(t *testing.T) {
	wan := wanFixture(wanWith(wanFullBlocks()))
	col, _, r := wan.apply(t)
	col.answer = func(doc map[string]any) {
		for _, key := range []string{
			"wan_networkgroup", "wan_egress_qos", "wan_egress_qos_enabled", "wan_dns1", "wan_dns2", "wan_ipv6_dns1",
			"wan_ipv6_dns2", "wan_dns_preference", "wan_ipv6_dns_preference", "wan_dhcp_cos", "wan_dhcp_options",
			"wan_dhcpv6_cos", "wan_dhcpv6_pd_size", "wan_dhcpv6_options", "ipv6_wan_delegation_type",
			"wan_smartq_enabled", "wan_smartq_up_rate", "wan_smartq_down_rate", "upnp_enabled", "upnp_wan_interface",
			"upnp_nat_pmp_enabled", "upnp_secure_mode", "wan_load_balance_type", "wan_load_balance_weight",
			"wan_failover_priority", "igmp_proxy_for", "wan_provider_capabilities",
		} {
			delete(doc, key)
		}
	}
	r.requireNoChanges(t, wan.config)
	r.requireAttr(t, "networkgroup", "WAN")
}

// A WAN this resource created is deleted with it.
func TestWANDestroyDeletesWhatItCreated(t *testing.T) {
	col, c, r := wanFixture(wanWith(nil)).apply(t)
	r.destroy(t)
	writes := c.takeWrites()
	if len(writes) != 1 || writes[0].Method != http.MethodDelete || writes[0].Body["name"] != "Internet 1" {
		t.Errorf("the destroy sent %v, want one DELETE naming the WAN", writes)
	}
	if len(col.docs) != 0 {
		t.Errorf("the controller still stores %v", col.docs)
	}
}

// The controller can turn wan_dslite_remote_host_auto back on. The apply
// succeeds, and the next refresh shows what is stored.
func TestWANDsliteAutoForcedOn(t *testing.T) {
	cols := wanCollections()
	cols[0].store = func(body map[string]any) { body["wan_dslite_remote_host_auto"] = true }
	c := newWireController(t, cols...)
	r := newWireResource(t, c.url, "unifi_wan")
	config := wanWith(map[string]any{
		"type": "dslite", "wan_dslite_remote_host": "aftr.example", "wan_dslite_remote_host_auto": false,
	})
	r.apply(t, config)
	r.apply(t, merged(config, map[string]any{"name": "renamed"}))
	r.requireAttr(t, "wan_dslite_remote_host_auto", false)
	r.refresh(t)
	r.requireAttr(t, "wan_dslite_remote_host_auto", true)
}

// A disabled WAN that is taken over stays disabled unless the configuration
// enables it.
func TestWANAdoptKeepsADisabledUplink(t *testing.T) {
	col := wanTakenCollection()
	col.docs[1]["enabled"] = false
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_wan")
	config := map[string]any{"name": "Backup", "networkgroup": "WAN2"}
	r.apply(t, config)
	r.requireNoChanges(t, config)
	config["name"] = "Backup 2"
	r.apply(t, config)
	if got := col.docs[1]["enabled"]; got != false {
		t.Errorf("enabled = %v on the adopted WAN, want it left false", got)
	}
	r.apply(t, merged(config, map[string]any{"enabled": true}))
	if got := col.docs[1]["enabled"]; got != true {
		t.Errorf("enabled = %v, want the configured true", got)
	}
}

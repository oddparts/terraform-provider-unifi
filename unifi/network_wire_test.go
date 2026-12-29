package unifi

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func networkCollection() *wireCollection {
	return &wireCollection{path: "/api/s/default/rest/networkconf", v1: true}
}

func networkCollections() []*wireCollection {
	return []*wireCollection{networkCollection(), {path: "/api/s/branch/rest/networkconf", v1: true}}
}

func networkBase() map[string]any {
	return map[string]any{"name": "lab", "subnet": "10.20.0.1/24"}
}

// networkWith is networkBase with one more layer of attributes.
func networkWith(extra map[string]any) map[string]any { return merged(networkBase(), extra) }

func networkFullDHCP(extra map[string]any) map[string]any {
	return merged(map[string]any{
		"enabled": true, "start": "10.20.0.50", "stop": "10.20.0.200",
		"gateway_enabled": true, "conflict_checking": true, "leasetime": "12h0m0s",
		"dns_enabled": true, "dns_servers": []any{"10.20.0.2", "10.20.0.3", "10.20.0.4", "10.20.0.5"},
		"ntp_enabled": true, "ntp_servers": []any{"10.20.0.6", "10.20.0.7"},
		"time_offset_enabled": true, "wpad_url": "http://wpad.example/wpad.dat",
		"tftp_server": "tftp.example", "unifi_controller": "10.20.0.8",
		"boot": map[string]any{"enabled": true, "server": "10.20.0.9", "filename": "pxelinux.0"},
		"wins": map[string]any{"enabled": true, "addresses": []any{"10.20.0.10", "10.20.0.11"}},
	}, extra)
}

func networkCorporateSteps() []wireStep {
	flat := networkWith(map[string]any{
		"purpose": "corporate", "third_party_gateway": false, "vlan": 20,
		"auto_scale": false, "enabled": false, "internet_access": false,
		"igmp_snooping": true, "network_isolation": true, "multicast_dns": true, "lte_lan": true,
		"domain_name": "lab.example", "firewall_zone_id": "bbbbbbbbbbbbbbbbbbbbbbb1",
		"gateway_type": "switch", "setting_preference": "manual",
		"ip_aliases": []any{"10.21.0.1/24"}, "ipv6_aliases": []any{"fd00:21::1/64"},
	})
	return []wireStep{
		{"create with only the required attributes", networkBase()},
		{"change one attribute", networkWith(map[string]any{"name": "lab-2"})},
		{"set the attributes outside the blocks", flat},
		{"every false and empty value", networkWith(map[string]any{
			"name": "lab", "auto_scale": false, "enabled": false, "internet_access": false,
			"igmp_snooping": false, "network_isolation": false, "multicast_dns": false, "lte_lan": false,
			"ip_aliases": []any{}, "ipv6_aliases": []any{}, "nat_outbound_ip_addresses": []any{},
			"setting_preference": "auto", "gateway_type": "default",
			"vlan": 20,
		})},
		{"every flag that defaults to true", networkWith(map[string]any{
			"vlan": 20, "auto_scale": true, "enabled": true, "internet_access": true,
		})},
		{"remove the VLAN", networkBase()},
		{"empty strings", networkWith(map[string]any{"domain_name": "", "firewall_zone_id": ""})},
	}
}

func networkIPv6Steps() []wireStep {
	return []wireStep{
		{"create with a static IPv6 subnet and router advertisements", networkWith(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"ipv6_client_address_assignment": "slaac", "ipv6_ra": true, "ipv6_ra_priority": "high",
			"ipv6_ra_preferred_lifetime": "4h0m0s", "ipv6_ra_valid_lifetime": "24h0m0s",
		})},
		{"zero lifetimes and no router advertisements", networkWith(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"ipv6_client_address_assignment": "dhcpv6", "ipv6_ra": false, "ipv6_ra_priority": "low",
			"ipv6_ra_preferred_lifetime": "0s", "ipv6_ra_valid_lifetime": "0s",
		})},
		{"add the DHCPv6 server", networkWith(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"dhcp_v6_server": map[string]any{
				"enabled": true, "dns_auto": false, "start": "::10", "stop": "::ff", "lease": 86400,
				"dns_servers": []any{"fd00:20::2", "fd00:20::3", "fd00:20::4", "fd00:20::5"},
			},
		})},
		{"shorten its DNS servers and zero its lease", networkWith(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"dhcp_v6_server": map[string]any{
				"enabled": false, "dns_auto": true, "start": "::10", "stop": "::ff", "lease": 0,
				"dns_servers": []any{"fd00:20::2"},
			},
		})},
		{"empty its strings and its DNS servers", networkWith(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"dhcp_v6_server": map[string]any{
				"enabled": true, "dns_auto": true, "start": "", "stop": "", "dns_servers": []any{},
			},
		})},
		{"remove the DHCPv6 server", networkWith(map[string]any{
			"name":                "lab-2",
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
		})},
		{"prefix delegation", networkWith(map[string]any{
			"ipv6_interface_type": "pd", "ipv6_pd_interface": "wan", "ipv6_pd_prefixid": "a",
			"ipv6_pd_start": "::2", "ipv6_pd_stop": "::7d1", "ipv6_pd_auto_prefixid_enabled": true,
		})},
		{"prefix delegation from the second WAN with an empty prefix id", networkWith(map[string]any{
			"ipv6_interface_type": "pd", "ipv6_pd_interface": "wan2", "ipv6_pd_prefixid": "",
			"ipv6_pd_start": "::2", "ipv6_pd_stop": "::7d1", "ipv6_pd_auto_prefixid_enabled": false,
		})},
		{"empty the delegated range and the static subnet", networkWith(map[string]any{
			"ipv6_interface_type": "pd", "ipv6_pd_interface": "wan2", "ipv6_static_subnet": "",
			"ipv6_pd_start": "", "ipv6_pd_stop": "",
		})},
		{"no IPv6", networkWith(map[string]any{"ipv6_interface_type": "none"})},
	}
}

func networkDHCPSteps() []wireStep {
	return []wireStep{
		{"create with an empty DHCP server", networkWith(map[string]any{"dhcp_server": map[string]any{}})},
		{"set every DHCP server attribute", networkWith(map[string]any{"dhcp_server": networkFullDHCP(nil)})},
		{"change one DHCP server attribute", networkWith(map[string]any{
			"dhcp_server": networkFullDHCP(map[string]any{"stop": "10.20.0.150"}),
		})},
		{"shorten every list", networkWith(map[string]any{"dhcp_server": networkFullDHCP(map[string]any{
			"dns_servers": []any{"10.20.0.2"}, "ntp_servers": []any{"10.20.0.6"},
			"wins": map[string]any{"enabled": true, "addresses": []any{"10.20.0.10"}},
		})})},
		{"empty every list and string", networkWith(map[string]any{"dhcp_server": networkFullDHCP(map[string]any{
			"dns_servers": []any{}, "ntp_servers": []any{}, "wpad_url": "", "tftp_server": "",
			"boot": map[string]any{"enabled": true, "server": "", "filename": ""},
			"wins": map[string]any{"enabled": true, "addresses": []any{}},
		})})},
		{"disable every DHCP server flag", networkWith(map[string]any{"dhcp_server": map[string]any{
			"enabled": false, "start": "10.20.0.50", "stop": "10.20.0.200",
			"gateway_enabled": false, "conflict_checking": false, "dns_enabled": false,
			"ntp_enabled": false, "time_offset_enabled": false,
			"boot": map[string]any{"enabled": false}, "wins": map[string]any{"enabled": false},
		}})},
		{"remove the DHCP server block", networkWith(map[string]any{"name": "lab-2"})},
	}
}

func networkGuardingAndRelaySteps() []wireStep {
	return []wireStep{
		{"create with a relay and no DHCP server", networkWith(map[string]any{
			"dhcp_relay": map[string]any{"enabled": true, "servers": []any{"10.30.0.1", "10.30.0.2"}},
		})},
		{"change the relay servers", networkWith(map[string]any{
			"dhcp_relay": map[string]any{"enabled": true, "servers": []any{"10.30.0.3"}},
		})},
		{"empty the relay servers", networkWith(map[string]any{
			"dhcp_relay": map[string]any{"enabled": false, "servers": []any{}},
		})},
		{"relay without a server list", networkWith(map[string]any{
			"dhcp_relay": map[string]any{"enabled": true},
		})},
		{"swap the relay for guarding with three servers", networkWith(map[string]any{
			"dhcp_guarding": map[string]any{
				"enabled": true, "servers": []any{"10.20.0.1", "10.20.0.2", "10.20.0.3"},
			},
		})},
		{"guarding with one server", networkWith(map[string]any{
			"dhcp_guarding": map[string]any{"enabled": true, "servers": []any{"10.20.0.4"}},
		})},
		{"guarding with an empty server list", networkWith(map[string]any{
			"dhcp_guarding": map[string]any{"enabled": false, "servers": []any{}},
		})},
		{"guarding off", networkWith(map[string]any{"dhcp_guarding": map[string]any{"enabled": false}})},
		{"remove guarding", networkWith(map[string]any{"name": "lab-2"})},
	}
}

func networkGuestSteps() []wireStep {
	guest := func(extra map[string]any) map[string]any {
		return networkWith(merged(map[string]any{"purpose": "guest"}, extra))
	}
	return []wireStep{
		{"create a guest network", guest(nil)},
		{"change one attribute", guest(map[string]any{"vlan": 30})},
		{"set the blocks", guest(map[string]any{
			"vlan": 30, "dhcp_server": networkFullDHCP(nil), "igmp_snooping": true, "multicast_dns": true,
			"dhcp_guarding":       map[string]any{"enabled": true, "servers": []any{"10.20.0.1"}},
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
			"dhcp_v6_server": map[string]any{"enabled": true, "dns_servers": []any{"fd00:20::2"}},
		})},
		{"remove the blocks", guest(map[string]any{"vlan": 30, "name": "visitors-2"})},
	}
}

func networkVLANOnlySteps() []wireStep {
	return []wireStep{
		{"create from third_party_gateway", map[string]any{"name": "transit", "vlan": 40, "third_party_gateway": true}},
		{"say the same with purpose", map[string]any{"name": "transit-2", "vlan": 40, "purpose": "vlan-only"}},
		{"set what a VLAN-only network carries", map[string]any{
			"name": "transit-2", "vlan": 41, "purpose": "vlan-only", "enabled": false, "igmp_snooping": true,
			"network_isolation": true,
			"dhcp_guarding":     map[string]any{"enabled": true, "servers": []any{"10.40.0.1", "10.40.0.2"}},
		}},
		{"set what it drops", map[string]any{
			"name": "transit-2", "vlan": 41, "purpose": "vlan-only", "subnet": "10.40.0.1/24",
			"auto_scale": false, "internet_access": false, "gateway_type": "switch", "lte_lan": true,
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:40::1/64", "domain_name": "lab.example",
			"setting_preference": "manual", "multicast_dns": true,
		}},
	}
}

func networkPurposeSteps() []wireStep {
	settled := map[string]any{"vlan": 50, "dhcp_server": map[string]any{
		"enabled": true, "start": "10.20.0.50", "stop": "10.20.0.200",
	}}
	as := func(purpose string) map[string]any {
		return networkWith(merged(settled, map[string]any{"purpose": purpose}))
	}
	return []wireStep{
		{"create corporate", as("corporate")},
		{"corporate to guest", as("guest")},
		{"guest to corporate", as("corporate")},
		{"corporate to vlan-only", as("vlan-only")},
		{"vlan-only to corporate", as("corporate")},
		{"vlan-only to guest", as("guest")},
	}
}

// networkStatedPurposeSteps names third_party_gateway as well as purpose.
func networkStatedPurposeSteps() []wireStep {
	as := func(purpose string, thirdParty bool) map[string]any {
		return networkWith(map[string]any{"vlan": 50, "purpose": purpose, "third_party_gateway": thirdParty})
	}
	return []wireStep{
		{"create vlan-only", as("vlan-only", true)},
		{"vlan-only to corporate", as("corporate", false)},
		{"corporate to vlan-only", as("vlan-only", true)},
		{"vlan-only to guest", as("guest", false)},
		{"guest to corporate", as("corporate", false)},
	}
}

const (
	networkKeepsRemoved       = "removing an optional attribute leaves its value on the controller"
	networkIgnoresEmpty       = "an empty string or list is accepted but never stored, so the plan repeats"
	networkKeepsGuardingSlots = "a shorter dhcp_guarding.servers leaves the old servers in the later slots"
	networkStaysVLANOnly      = "a purpose other than vlan-only is overruled by the third_party_gateway in state"
	networkStaysThirdParty    = "third_party_gateway = false is overruled by the vlan-only purpose in state"
	networkKeepsDHCPv6Slots   = "a shorter dhcp_v6_server.dns_servers leaves the old servers in the later slots"
	networkNATTags            = "nat_outbound_ip_addresses cannot be encoded: its model has invalid tfsdk tags"
	networkVLANOnlyZone       = "firewall_zone_id on a vlan-only network is never sent"
)

// networkPreferenceSteps turns on, one at a time, each flag that makes the
// provider plan setting_preference = "manual" by itself.
func networkPreferenceSteps() []wireStep {
	flags := func(on string, extra map[string]any) map[string]any {
		return networkWith(merged(map[string]any{
			"igmp_snooping": on == "igmp_snooping",
			"dhcp_guarding": map[string]any{"enabled": on == "dhcp_guarding", "servers": []any{"10.20.0.1"}},
			"dhcp_relay":    map[string]any{"enabled": on == "dhcp_relay", "servers": []any{"10.30.0.1"}},
			"dhcp_server": map[string]any{
				"enabled": on != "dhcp_relay", "dns_enabled": on == "dns_enabled", "dns_servers": []any{"10.20.0.2"},
				"ntp_enabled": on == "ntp_enabled", "ntp_servers": []any{"10.20.0.3"},
				"time_offset_enabled": on == "time_offset_enabled",
			},
		}, extra))
	}
	steps := []wireStep{{"create with no flag on", flags("", nil)}}
	for _, flag := range []string{
		"igmp_snooping", "dhcp_guarding", "dhcp_relay", "dns_enabled", "ntp_enabled", "time_offset_enabled",
	} {
		steps = append(steps,
			wireStep{flag + " and setting_preference auto", flags(flag, map[string]any{"setting_preference": "auto"})},
			wireStep{flag + " alone", flags(flag, nil)})
	}
	return steps
}

func networkScenarios() map[string]wireScenario {
	return map[string]wireScenario{
		"network": {networkCorporateSteps(), map[string]string{
			"remove the VLAN": networkKeepsRemoved, "empty strings": networkIgnoresEmpty,
		}},
		"network_ipv6": {networkIPv6Steps(), map[string]string{
			"shorten its DNS servers and zero its lease":      networkKeepsDHCPv6Slots,
			"empty its strings and its DNS servers":           networkIgnoresEmpty,
			"empty the delegated range and the static subnet": networkIgnoresEmpty,
			"no IPv6": networkKeepsRemoved,
		}},
		"network_dhcp": {networkDHCPSteps(), map[string]string{
			"empty every list and string":    networkIgnoresEmpty,
			"disable every DHCP server flag": networkKeepsRemoved,
		}},
		"network_guarding_relay": {networkGuardingAndRelaySteps(), map[string]string{
			"empty the relay servers":            networkIgnoresEmpty,
			"guarding with one server":           networkKeepsGuardingSlots,
			"guarding with an empty server list": networkIgnoresEmpty,
			"guarding off":                       networkKeepsRemoved,
		}},
		"network_guest":     {steps: networkGuestSteps()},
		"network_vlan_only": {steps: networkVLANOnlySteps()},
		"network_purpose": {networkPurposeSteps(), map[string]string{
			"vlan-only to corporate": networkStaysVLANOnly,
			"vlan-only to guest":     networkStaysVLANOnly,
		}},
		"network_purpose_guest": {steps: []wireStep{
			{"create guest", networkWith(map[string]any{"vlan": 50, "purpose": "guest"})},
			{"guest to vlan-only", networkWith(map[string]any{"vlan": 50, "purpose": "vlan-only"})},
		}},
		"network_stated_purpose": {steps: networkStatedPurposeSteps()},
		"network_preference":     {steps: networkPreferenceSteps()},
		"network_site": {steps: []wireStep{
			{"create in another site", networkWith(map[string]any{"site": "branch"})},
			{"change one attribute", networkWith(map[string]any{"site": "branch", "name": "lab-2"})},
		}},
	}
}

func TestNetworkWire(t *testing.T) {
	runWireScenarios(t, "unifi_network", networkCollections, networkScenarios())
}

func TestNetworkWireCoverage(t *testing.T) {
	requireWireCoverage(t, "unifi_network", map[string]string{
		"nat_outbound_ip_addresses":                   networkNATTags,
		"nat_outbound_ip_addresses.ip_address":        networkNATTags,
		"nat_outbound_ip_addresses.ip_address_pool":   networkNATTags,
		"nat_outbound_ip_addresses.mode":              networkNATTags,
		"nat_outbound_ip_addresses.wan_network_group": networkNATTags,
		`site=""`: "an empty site is the provider's own site, as if unset",
	}, networkScenarios())
}

func TestNetworkTraps(t *testing.T) {
	block := func(name string, value map[string]any) map[string]any {
		return networkWith(map[string]any{name: value})
	}
	server := func(extra map[string]any) map[string]any {
		return block("dhcp_server", merged(map[string]any{"start": "10.20.0.50", "stop": "10.20.0.200"}, extra))
	}
	static := func(extra map[string]any) map[string]any {
		return networkWith(merged(map[string]any{
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64",
		}, extra))
	}
	v6 := func(extra map[string]any) map[string]any {
		return static(map[string]any{"dhcp_v6_server": merged(map[string]any{"enabled": true}, extra)})
	}
	pair := func(before, after map[string]any) []map[string]any { return []map[string]any{before, after} }
	runWireTraps(t, "unifi_network", networkCollections, map[string]wireTrap{
		"vlan removed":   {networkKeepsRemoved, pair(networkWith(map[string]any{"vlan": 20}), networkBase())},
		"subnet removed": {networkKeepsRemoved, pair(networkBase(), map[string]any{"name": "lab"})},
		"ipv6_pd_interface removed": {networkKeepsRemoved, pair(
			networkWith(map[string]any{"ipv6_interface_type": "pd", "ipv6_pd_interface": "wan2"}),
			networkWith(map[string]any{"ipv6_interface_type": "none"}))},
		"dns_servers removed": {networkKeepsRemoved, pair(
			server(map[string]any{"dns_enabled": true, "dns_servers": []any{"10.20.0.2"}}), server(nil))},
		"ntp_servers removed": {networkKeepsRemoved, pair(
			server(map[string]any{"ntp_enabled": true, "ntp_servers": []any{"10.20.0.2"}}), server(nil))},
		"wpad_url removed":    {networkKeepsRemoved, pair(server(map[string]any{"wpad_url": "http://wpad.example/"}), server(nil))},
		"tftp_server removed": {networkKeepsRemoved, pair(server(map[string]any{"tftp_server": "tftp.example"}), server(nil))},
		"unifi_controller removed": {networkKeepsRemoved, pair(
			server(map[string]any{"unifi_controller": "10.20.0.8"}), server(nil))},
		"wins addresses removed": {"", pair(
			server(map[string]any{"wins": map[string]any{"enabled": true, "addresses": []any{"10.20.0.10"}}}),
			server(map[string]any{"wins": map[string]any{"enabled": false}}))},
		"DHCPv6 dns_servers removed": {networkKeepsRemoved, pair(v6(map[string]any{"dns_servers": []any{"fd00:20::2"}}), v6(nil))},
		"DHCPv6 lease removed":       {networkKeepsRemoved, pair(v6(map[string]any{"lease": 600}), v6(nil))},
		"relay servers removed": {networkKeepsRemoved, pair(
			block("dhcp_relay", map[string]any{"enabled": true, "servers": []any{"10.30.0.1"}}),
			block("dhcp_relay", map[string]any{"enabled": false}))},
		"guarding servers removed": {networkKeepsRemoved, pair(
			block("dhcp_guarding", map[string]any{"enabled": true, "servers": []any{"10.20.0.1"}}),
			block("dhcp_guarding", map[string]any{"enabled": false}))},
		"guarding servers shortened": {networkKeepsGuardingSlots, pair(
			block("dhcp_guarding", map[string]any{"enabled": true, "servers": []any{"10.20.0.1", "10.20.0.2"}}),
			block("dhcp_guarding", map[string]any{"enabled": true, "servers": []any{"10.20.0.1"}}))},
		"domain_name emptied": {networkIgnoresEmpty, pair(
			networkWith(map[string]any{"domain_name": "lab.example"}), networkWith(map[string]any{"domain_name": ""}))},
		"empty dns_servers":   {networkIgnoresEmpty, pair(networkBase(), server(map[string]any{"dns_servers": []any{}}))},
		"empty relay servers": {networkIgnoresEmpty, pair(networkBase(), block("dhcp_relay", map[string]any{"enabled": false, "servers": []any{}}))},
		"vlan-only to corporate": {networkStaysVLANOnly, pair(
			networkWith(map[string]any{"vlan": 50, "purpose": "vlan-only"}),
			networkWith(map[string]any{"vlan": 50, "purpose": "corporate"}))},
		"vlan-only to guest": {networkStaysVLANOnly, pair(
			networkWith(map[string]any{"vlan": 50, "purpose": "vlan-only"}),
			networkWith(map[string]any{"vlan": 50, "purpose": "guest"}))},
		"DHCPv6 dns_servers shortened": {networkKeepsDHCPv6Slots, pair(
			v6(map[string]any{"dns_servers": []any{"fd00:20::2", "fd00:20::3"}}),
			v6(map[string]any{"dns_servers": []any{"fd00:20::2"}}))},
		"third_party_gateway turned off": {networkStaysThirdParty, pair(
			networkWith(map[string]any{"vlan": 50, "third_party_gateway": true}),
			networkWith(map[string]any{"vlan": 50, "third_party_gateway": false}))},
		"nat_outbound_ip_addresses set": {networkNATTags, []map[string]any{networkWith(map[string]any{
			"nat_outbound_ip_addresses": []any{map[string]any{"mode": "ip_address", "ip_address": "10.99.0.5", "wan_network_group": "WAN"}},
		})}},
		"firewall_zone_id on vlan-only": {networkVLANOnlyZone, []map[string]any{{
			"name": "transit", "vlan": 40, "purpose": "vlan-only", "firewall_zone_id": "bbbbbbbbbbbbbbbbbbbbbbb1",
		}}},
	})
}

const networkID = "000000000000000000000001"

func networkFixture(config map[string]any) wireFixture {
	return wireFixture{"unifi_network", networkCollections, config}
}

func TestNetworkImportThenEmptyPlan(t *testing.T) {
	for name, config := range map[string]map[string]any{
		"corporate": networkBase(),
		"every block": networkWith(map[string]any{
			"vlan": 20, "dhcp_server": networkFullDHCP(nil), "domain_name": "lab.example",
			"dhcp_guarding":       map[string]any{"enabled": true, "servers": []any{"10.20.0.1"}},
			"dhcp_v6_server":      map[string]any{"enabled": true, "dns_servers": []any{"fd00:20::2"}, "lease": 600},
			"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:20::1/64", "multicast_dns": true,
		}),
		"relay":     networkWith(map[string]any{"dhcp_relay": map[string]any{"enabled": true, "servers": []any{"10.30.0.1"}}}),
		"guest":     networkWith(map[string]any{"purpose": "guest"}),
		"vlan-only": {"name": "lab", "vlan": 40, "purpose": "vlan-only"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, handle := range []string{networkID, "default:" + networkID, "lab", "name=lab"} {
				networkFixture(config).requireImport(t, handle)
			}
		})
	}
}

// NAT addresses made in the UniFi UI must not stop the network being updated.
func TestNetworkUpdateBesideStoredNATAddresses(t *testing.T) {
	skipKnown(t, networkNATTags)
	col, _, r := networkFixture(networkBase()).apply(t)
	col.docs[0]["nat_outbound_ip_addresses"] = []any{map[string]any{"mode": "all", "ip_address": ""}}
	r.refresh(t)
	r.apply(t, networkWith(map[string]any{"name": "lab-2"}))
}

func TestNetworkUnmodelledKeySurvives(t *testing.T) {
	networkFixture(networkBase()).requireUnmodelledKeySurvives(t, map[string]any{"name": "lab-2"})
}

func TestNetworkDriftIsSeen(t *testing.T) {
	network := networkFixture(networkWith(map[string]any{
		"vlan": 20, "dhcp_server": networkFullDHCP(nil), "multicast_dns": true, "purpose": "corporate",
	}))
	network.requireDriftSeen(t, "vlan", map[string]any{"vlan": 21})
	network.requireDriftSeen(t, "purpose", map[string]any{"purpose": "guest"})
	network.requireDriftSeen(t, "stop", map[string]any{"dhcpd_stop": "10.20.0.99"})
	network.requireDriftSeen(t, "wins", map[string]any{"dhcpd_wins_enabled": false})
}

// A controller that forces multicast_dns off must not make the plan repeat.
func TestNetworkForcedMulticastDNSIsQuiet(t *testing.T) {
	network := networkFixture(networkWith(map[string]any{"multicast_dns": true}))
	col, _, r := network.apply(t)
	col.docs[0]["mdns_enabled"] = false
	r.requireNoChanges(t, network.config)
	r.requireAttr(t, "multicast_dns", true)
}

// A network that says nothing about internet access has it.
func TestNetworkUnreportedInternetAccessIsOn(t *testing.T) {
	network := networkFixture(networkWith(map[string]any{"internet_access": true}))
	col, _, r := network.apply(t)
	delete(col.docs[0], "internet_access_enabled")
	r.requireNoChanges(t, network.config)
	r.requireAttr(t, "internet_access", true)
}

func TestNetworkDroppedValueIsSeen(t *testing.T) {
	network := networkFixture(networkWith(map[string]any{
		"igmp_snooping": true, "domain_name": "lab.example",
		"dhcp_guarding": map[string]any{"enabled": true, "servers": []any{"10.20.0.1"}},
	}))
	network.requireDroppedValueSeen(t, "igmp_snooping", "igmp_snooping")
	network.requireDroppedValueSeen(t, "domain_name", "domain_name")
	network.requireDroppedValueSeen(t, "enabled", "dhcpguard_enabled")
}

// The controller stores little of a VLAN-only network and reports none of it.
func TestNetworkVLANOnlyKeepsWhatIsNotReported(t *testing.T) {
	network := networkFixture(map[string]any{
		"name": "transit", "vlan": 40, "purpose": "vlan-only", "subnet": "10.40.0.1/24",
		"auto_scale": false, "internet_access": false, "gateway_type": "switch", "lte_lan": true,
		"ipv6_interface_type": "static", "ipv6_static_subnet": "fd00:40::1/64", "ipv6_pd_interface": "wan",
		"ipv6_pd_prefixid": "a", "ipv6_pd_start": "::2", "ipv6_pd_stop": "::ff", "ipv6_pd_auto_prefixid_enabled": true,
		"ipv6_ra": true, "ipv6_ra_priority": "high", "ipv6_ra_preferred_lifetime": "1h0m0s", "ipv6_ra_valid_lifetime": "2h0m0s",
		"ipv6_client_address_assignment": "slaac", "domain_name": "lab.example", "setting_preference": "manual",
	})
	col, _, r := network.apply(t)
	for _, key := range []string{"ip_subnet", "auto_scale_enabled", "ipv6_subnet", "setting_preference"} {
		if value, stored := col.docs[0][key]; stored {
			t.Errorf("the write sent %s = %v", key, value)
		}
	}
	r.requireNoChanges(t, network.config)
	r.requireAttr(t, "subnet", "10.40.0.1/24")
}

const networkHotspotZone = "ccccccccccccccccccccccc1"

func networkZoneCollection(keys ...string) *wireCollection {
	col := &wireCollection{path: "/v2/api/site/default/firewall/zone"}
	for _, key := range keys {
		id := "ccccccccccccccccccccccc2"
		if key == "hotspot" {
			id = networkHotspotZone
		}
		col.docs = append(col.docs, map[string]any{"_id": id, "name": key, "zone_key": key, "network_ids": []any{}})
	}
	return col
}

// On Network 11 the plan carries the hotspot zone for a guest network.
func TestNetworkGuestZoneWire(t *testing.T) {
	c := newWireController(t, networkCollection(), networkZoneCollection("internal", "hotspot"))
	c.version = "11.1.61"
	r := newWireResource(t, c.url, "unifi_network")
	guest := networkWith(map[string]any{"purpose": "guest"})
	requireWire(t, "network_guest_zone", c, r, []wireStep{
		{"create corporate", networkWith(map[string]any{"purpose": "corporate"})},
		{"corporate to guest takes the hotspot zone", guest},
		{"change another attribute", merged(guest, map[string]any{"name": "lab-2"})},
		{"guest to corporate with a stated zone", networkWith(map[string]any{
			"purpose": "corporate", "firewall_zone_id": "ccccccccccccccccccccccc2",
		})},
		{"guest with a stated zone", merged(guest, map[string]any{"firewall_zone_id": "ccccccccccccccccccccccc2"})},
	})
}

// Without a zone to go to, the plan fails instead of never converging.
func TestNetworkGuestZoneRefusals(t *testing.T) {
	guest := networkWith(map[string]any{"purpose": "guest"})
	refused := func(t *testing.T, r *wireResource, set map[string]any) {
		t.Helper()
		config := r.config(t, set)
		resp, err := r.server.PlanResourceChange(t.Context(), &tfprotov6.PlanResourceChangeRequest{
			TypeName: r.typeName, PriorState: dynamicValue(t, r.typ, r.state), PriorPrivate: r.private,
			ProposedNewState: dynamicValue(t, r.typ, proposedObject(t, r.schema.Block, r.state, config)),
			Config:           dynamicValue(t, r.typ, config), PriorIdentity: r.identity,
		})
		if err != nil {
			t.Fatalf("PlanResourceChange: %v", err)
		}
		if text := protoErrorText(resp.Diagnostics); !strings.Contains(text, "firewall_zone_id") {
			t.Errorf("the plan says %q, want it to ask for firewall_zone_id", text)
		}
	}
	t.Run("no hotspot zone", func(t *testing.T) {
		c := newWireController(t, networkCollection(), networkZoneCollection("internal"))
		c.version = "11.1.61"
		refused(t, newWireResource(t, c.url, "unifi_network"), guest)
	})
	t.Run("leaving guest without a zone", func(t *testing.T) {
		c := newWireController(t, networkCollection(), networkZoneCollection("hotspot"))
		c.version = "11.1.61"
		r := newWireResource(t, c.url, "unifi_network")
		r.apply(t, guest)
		refused(t, r, networkWith(map[string]any{"purpose": "corporate"}))
	})
}

// A controller that fills in a DHCP range and lease the plan holds as null
// must not make the apply inconsistent.
func TestNetworkDHCPRangeFilledByTheController(t *testing.T) {
	col := networkCollection()
	c := newWireController(t, col)
	r := newWireResource(t, c.url, "unifi_network")
	vlanOnly := networkWith(map[string]any{"vlan": 50, "purpose": "vlan-only", "third_party_gateway": true})
	corporate := networkWith(map[string]any{"vlan": 50, "purpose": "corporate", "third_party_gateway": false})
	r.apply(t, vlanOnly)
	r.refresh(t)
	col.answer = func(doc map[string]any) {
		doc["dhcpd_start"], doc["dhcpd_stop"], doc["dhcpd_leasetime"] = "10.20.0.6", "10.20.0.254", 86400
	}
	r.apply(t, corporate)
	r.requireNoChanges(t, corporate)
}

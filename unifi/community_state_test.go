package unifi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Each testdata/community fixture is a state instance written by
// ubiquiti-community/unifi 0.70.2 applying the fixture's config against a
// recording controller, with the documents that apply left there.
type communityFixture struct {
	Config      string                      `json:"config"`
	Instance    communityInstance           `json:"instance"`
	Collections map[string][]map[string]any `json:"collections"`
}

type communityInstance struct {
	SchemaVersion         int64           `json:"schema_version"`
	Attributes            json.RawMessage `json:"attributes"`
	IdentitySchemaVersion int64           `json:"identity_schema_version"`
	Identity              json.RawMessage `json:"identity,omitempty"`
}

type communityCase struct {
	collections func() []*wireCollection
	// config is the same object written for this provider.
	config map[string]any
}

const communityID = "000000000000000000000001"

// communityDiffers lists what still plans a change, which loading cannot settle.
var communityDiffers = map[string][]string{
	// 0.70.2 writes ipsec_ike_*; this provider reads ipsec_encryption and its siblings.
	"site_to_site_vpn": {"ike_dh_group", "ike_encryption", "ike_hash"},
	// This provider plans "manual" once DHCP is configured; 0.70.2 stored "auto".
	"network": {"setting_preference"},
}

var communityCases = map[string]communityCase{
	"account": {radiusUsers, map[string]any{
		"name": "printer", "password": "correct-horse", "vlan": 20,
		"tunnel_type": 13, "tunnel_medium_type": 6, "tunnel_config_type": "802.1x",
	}},
	"ap_group": {func() []*wireCollection { return []*wireCollection{apGroupWireCollection()} }, map[string]any{
		"name": "lab", "device_macs": []any{"aa:bb:cc:00:00:01"},
	}},
	"bgp": {func() []*wireCollection { return []*wireCollection{bgpWireCollection()} }, map[string]any{
		"config": "router bgp 64500\n",
	}},
	"client": {func() []*wireCollection { return clientSiteCollections("default") }, map[string]any{
		"mac": "01:23:45:67:89:d1", "name": "printer", "note": "upgrade test",
	}},
	"client_qos_rate": {rest("usergroup"), map[string]any{
		"name": "slow", "qos_rate_max_down": 1200, "qos_rate_max_up": 600,
	}},
	"device": {func() []*wireCollection { return []*wireCollection{storedSwitch()} }, map[string]any{
		"mac": "00:15:6d:00:00:03", "name": "switch", "allow_adoption": true, "forget_on_destroy": false,
		"port_override": []any{map[string]any{"index": 1, "name": "uplink", "poe_mode": "auto"}},
	}},
	"dns_record": {func() []*wireCollection { return []*wireCollection{dnsRecordCollection()} }, map[string]any{
		"name": "host.example", "record_type": "A", "value": "10.0.0.1", "ttl": "5m0s",
	}},
	"dynamic_dns": {rest("dynamicdns"), map[string]any{ //nolint:misspell // the endpoint
		"service": "dyndns", "host_name": "home.example.com", "server": "dyndns.example.com",
		"login": "admin", "password": "correct-horse",
	}},
	"firewall_group": {rest("firewallgroup"), map[string]any{
		"name": "servers", "type": "address-group", "members": []any{"10.0.0.1", "10.0.0.2"},
	}},
	"firewall_policy": {communityFirewallPolicies, map[string]any{
		"name": "block", "action": "BLOCK",
		"source":      map[string]any{"zone_id": communityID, "matching_target": "ANY"},
		"destination": map[string]any{"zone_id": "000000000000000000000002", "matching_target": "ANY"},
	}},
	"firewall_rule": {rest("firewallrule"), map[string]any{
		"name": "drop-web", "action": "drop", "ruleset": "LAN_IN", "rule_index": 2000, "protocol": "tcp",
		"src_address": "10.0.0.5", "src_mac": "00:11:22:33:44:55", "dst_port": "443", "dst_address": "10.0.0.6",
		"state_established": true, "state_related": true,
	}},
	"firewall_zone": {func() []*wireCollection { return []*wireCollection{firewallZoneCollection()} }, map[string]any{
		"name": "iot", "network_ids": []any{},
	}},
	"nat": {func() []*wireCollection { return []*wireCollection{natCollection()} }, map[string]any{
		"description": "masq", "type": "MASQUERADE", "out_interface": communityID, "protocol": "all", "rule_index": 1,
		"source_filter": map[string]any{"filter_type": "NONE"}, "destination_filter": map[string]any{"filter_type": "NONE"},
	}},
	"network": {networkCollections, map[string]any{
		"name": "lab", "subnet": "10.20.0.1/24", "vlan": 20,
		"dhcp_server": map[string]any{
			"enabled": true, "start": "10.20.0.10", "stop": "10.20.0.200",
			"dns_enabled": true, "dns_servers": []any{"10.20.0.2"},
			"ntp_enabled": true, "ntp_servers": []any{"10.20.0.3"},
		},
	}},
	"port_forward": {func() []*wireCollection { return []*wireCollection{portForwardCollection()} }, map[string]any{
		"name": "web", "wan": map[string]any{"interface": "wan", "port": "80"},
		"forward": map[string]any{"ip": "10.0.0.2", "port": "80"},
	}},
	"port_profile": {portProfileCollections, map[string]any{
		"name": "desk", "op_mode": "switch", "autoneg": true,
		"dot1x_ctrl": "mac_based", "dot1x_idle_timeout": "5m0s",
		"egress_rate_limit_kbps_enabled": true, "egress_rate_limit_kbps": 5000,
		"lldpmed_enabled": true, "lldpmed_notify_enabled": true,
		"port_security_enabled": true, "port_security_mac_address": []any{"00:11:22:33:44:55"},
		"stormctrl_type": "rate", "stormctrl_bcast_enabled": true, "stormctrl_bcast_rate": 100,
		"stormctrl_mcast_enabled": true, "stormctrl_mcast_rate": 200,
		"stormctrl_ucast_enabled": true, "stormctrl_ucast_rate": 300,
	}},
	"power_supervisor": {func() []*wireCollection { return []*wireCollection{powerSupervisorCollection()} }, map[string]any{
		"device_mac": "aa:bb:cc:00:00:01",
	}},
	"radius_profile": {rest("radiusprofile"), map[string]any{
		"name": "corp", "interim_update_enabled": true, "interim_update_interval": "10m0s",
		"vlan_enabled": true, "vlan_wlan_mode": "optional",
		"auth_server": []any{map[string]any{"ip": "10.0.0.5", "port": 1812, "secret": "s3cret"}},
	}},
	"radius_user": {radiusUsers, map[string]any{
		"name": "printer", "password": "correct-horse", "vlan": 20,
		"tunnel_type": 13, "tunnel_medium_type": 6, "tunnel_config_type": "802.1x",
	}},
	"setting": {communitySettings, map[string]any{
		"mgmt": map[string]any{
			"auto_upgrade": true, "auto_upgrade_hour": 3,
			"ssh_enabled": true, "ssh_username": "admin", "ssh_password": "correct-horse",
		},
	}},
	"site": {siteCollections, map[string]any{"description": "Branch office"}},
	"site_to_site_vpn": {func() []*wireCollection { return []*wireCollection{siteToSiteVPNCollection()} }, map[string]any{
		"name": "branch", "peer_ip": "203.0.113.10", "pre_shared_key": "correct-horse-battery",
		"remote_subnets": []any{"10.30.0.0/24"},
		"ike_encryption": "aes256", "ike_hash": "sha256", "ike_dh_group": 14, "ike_lifetime": "8h0m0s",
		"esp_encryption": "aes128", "esp_hash": "sha1", "esp_dh_group": 2, "esp_lifetime": "1h0m0s",
	}},
	"static_route": {rest("routing"), map[string]any{
		"name": "lab", "network": "10.40.0.0/24", "type": "nexthop-route", "distance": 1, "next_hop": "10.0.0.1",
		"gateway_type": "default",
	}},
	"traffic_route": {trafficRouteCollections, map[string]any{
		"description": "stream", "network_id": "0000000000000000000000c0",
		"destination": map[string]any{"domain": []any{"example.com"}},
	}},
	"vpn_client": {vpnClientCollections, map[string]any{
		"name": "tunnel", "subnet": "10.0.3.2/24",
		"wireguard": map[string]any{
			"private_key": "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg=",
			"peer":        map[string]any{"ip": "192.0.2.1", "port": 51820, "public_key": "7B+2Z3odPbDNsfVr+F8invj6/mBKLVaolOHXZoCaBA0="},
		},
	}},
	"vpn_server": {vpnServerCollections, map[string]any{
		"name": "road", "subnet": "10.100.0.1/24",
		"wireguard": map[string]any{"private_key": "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg=", "port": 51820},
	}},
	"wan": {wanCollections, map[string]any{
		"name": "Backup", "type": "dhcp", "networkgroup": "WAN2",
	}},
	"wireguard_peer": {communityWireguardPeers, map[string]any{
		"network_id": "net1", "name": "laptop", "interface_ip": "10.20.0.2", "public_key": wireguardPeerPublicKey,
	}},
	"wlan": {communityWLANs, map[string]any{
		"name": "home", "security": "wpapsk", "passphrase": "correct-horse",
		"user_group_id": communityID, "network_id": "000000000000000000000002",
		"wpa3_support": true, "wpa3_transition": true, "ap_group_ids": []any{communityID},
	}},
}

func rest(name string) func() []*wireCollection {
	return func() []*wireCollection { return []*wireCollection{restCollection("default", name)} }
}

func radiusUsers() []*wireCollection {
	return []*wireCollection{restCollection("default", "account"), radiusUserNetworks()}
}

func communityFirewallPolicies() []*wireCollection {
	policies := firewallPolicyCollection()
	policies.store = func(body map[string]any) { body["index"] = 10000 }
	return []*wireCollection{policies}
}

func communityWireguardPeers() []*wireCollection {
	return []*wireCollection{{
		path: "/v2/api/site/default/wireguard/net1/users", batch: true,
		store: func(body map[string]any) { body["network_id"] = "net1" },
	}}
}

func communityWLANs() []*wireCollection {
	groups := restCollection("default", "wlangroup")
	groups.docs = []map[string]any{{"_id": communityID, "name": "Default", "attr_hidden_id": "Default"}}
	return []*wireCollection{wlanCollection(), apGroupCollection(), groups}
}

func communitySettings() []*wireCollection {
	return []*wireCollection{settingCollection(settingDoc("mgmt", nil))}
}

// Upgrading the state, refreshing it and planning the same object in this
// schema must change nothing and write nothing.
func TestCommunityStateLoads(t *testing.T) {
	files, err := filepath.Glob("testdata/community/*.json")
	if err != nil || len(files) != len(communityCases) {
		t.Fatalf("%d fixtures for %d cases: %v", len(files), len(communityCases), err)
	}
	for name, c := range communityCases {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/community/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var fixture communityFixture
			if err := json.Unmarshal(raw, &fixture); err != nil {
				t.Fatal(err)
			}
			collections := c.collections()
			for _, col := range collections {
				col.docs = fixture.Collections[col.path]
			}
			controller := newWireController(t, collections...)
			r := newWireResource(t, controller.url, "unifi_"+name)
			loadState(t, r, fixture.Instance)
			requireDiffers(t, r.changes(t, c.config), communityDiffers[name])
			for _, write := range controller.takeWrites() {
				t.Errorf("loading the state wrote %s %s", write.Method, write.Path)
			}
		})
	}
}

// loadState does what core does with a stored instance before it refreshes.
func loadState(t *testing.T, r *wireResource, stored communityInstance) {
	t.Helper()
	ctx := context.Background()
	if stored.SchemaVersion > r.schema.Version {
		t.Fatalf("schema version %d is above ours, %d", stored.SchemaVersion, r.schema.Version)
	}
	upgraded, err := r.server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: r.typeName, Version: stored.SchemaVersion,
		RawState: &tfprotov6.RawState{JSON: stored.Attributes},
	})
	if err != nil {
		t.Fatalf("UpgradeResourceState: %v", err)
	}
	requireNoProtoErrors(t, "UpgradeResourceState", upgraded.Diagnostics)
	if r.state, err = upgraded.UpgradedState.Unmarshal(r.typ); err != nil {
		t.Fatalf("decode the upgraded state: %v", err)
	}
	r.identity = loadIdentity(t, r, stored)
}

func loadIdentity(t *testing.T, r *wireResource, stored communityInstance) *tfprotov6.ResourceIdentityData {
	t.Helper()
	ctx := context.Background()
	schemas, err := r.server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatalf("GetResourceIdentitySchemas: %v", err)
	}
	schema := schemas.IdentitySchemas[r.typeName]
	if schema == nil {
		return nil
	}
	if stored.IdentitySchemaVersion > schema.Version {
		t.Fatalf("identity version %d is above ours, %d", stored.IdentitySchemaVersion, schema.Version)
	}
	typ := schema.ValueType()
	if stored.IdentitySchemaVersion == schema.Version {
		// Core decodes this itself and refuses an attribute it does not know.
		if len(stored.Identity) == 0 {
			return nil
		}
		value, err := tftypes.ValueFromJSON(stored.Identity, typ) //nolint:staticcheck // what core does
		if err != nil {
			t.Fatalf("identity %s: %v", strings.TrimSpace(string(stored.Identity)), err)
		}
		dynamic, err := tfprotov6.NewDynamicValue(typ, value)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov6.ResourceIdentityData{IdentityData: &dynamic}
	}
	upgraded, err := r.server.UpgradeResourceIdentity(ctx, &tfprotov6.UpgradeResourceIdentityRequest{
		TypeName: r.typeName, Version: stored.IdentitySchemaVersion,
		RawIdentity: &tfprotov6.RawState{JSON: stored.Identity},
	})
	if err != nil {
		t.Fatalf("UpgradeResourceIdentity: %v", err)
	}
	requireNoProtoErrors(t, "UpgradeResourceIdentity", upgraded.Diagnostics)
	return upgraded.UpgradedIdentity
}

func requireDiffers(t *testing.T, changes, want []string) {
	t.Helper()
	var got []string
	for _, change := range changes {
		_, at, _ := strings.Cut(change, `AttributeName("`)
		name, _, _ := strings.Cut(at, `"`)
		got = append(got, name)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the plan changes %v, want %v:\n%s", got, want, strings.Join(changes, "\n"))
	}
}

// Every renamed value arrives, including the ones no fixture sets.
func TestCommunityRewritesKeepValues(t *testing.T) {
	cases := []struct {
		typeName string
		version  int64 // theirs
		state    string
		want     []string
	}{
		{
			"unifi_network", 2, `{"ipv6":{"interface_type":"pd","static_subnet":"fd00::/64","pd":{"start":"::2"},"ra":{"enabled":true,"priority":"high"}},
			"dhcp_v6_server":{"dns":{"auto":false,"servers":["fd00::1"]}}}`,
			[]string{
				"ipv6_interface_type", "ipv6_static_subnet", "ipv6_pd_start", "ipv6_ra", "ipv6_ra_priority",
				"dhcp_v6_server.dns_auto", "dhcp_v6_server.dns_servers",
			},
		},
		{
			"unifi_vpn_server", 1, `{"openvpn":{"ca":{"crt":"a","key":"b"},"server":{"crt":"c","key":"d"},"shared_client":{"crt":"e","key":"f"}}}`,
			[]string{
				"openvpn.ca_crt", "openvpn.ca_key", "openvpn.server_crt", "openvpn.server_key",
				"openvpn.shared_client_crt", "openvpn.shared_client_key",
			},
		},
		{
			"unifi_wan", 2, `{"dhcpv6":{"pd":{"size":56,"size_auto":false}},"dns":{"ipv6":{"preference":"manual","primary":"fd00::1","secondary":"fd00::2"}},
			"dslite":{"remote_host":"aftr.example","remote_host_auto":false}}`,
			[]string{
				"dhcpv6.pd_size", "dhcpv6.pd_size_auto", "dns.ipv6_preference", "dns.ipv6_primary", "dns.ipv6_secondary",
				"wan_dslite_remote_host", "wan_dslite_remote_host_auto",
			},
		},
		{
			"unifi_wlan", 2, `{"radius":{"profile_id":"p","mac_auth_enabled":true},"roaming_assistant_6e":{"enabled":true,"rssi":-70},
			"roaming_assistant_na":{"enabled":true,"rssi":-70},"wpa":{"enc":"ccmp","mode":"wpa2"},"wpa3":{"enhanced_192":true,"fast_roaming":true},
			"schedule":[{"day_of_week":"mon","duration":"1h0m0s","start":{"hour":1,"minute":2}}]}`,
			[]string{
				"radius_profile_id", "radius_mac_auth_enabled", "roaming_assistant_6e_enabled", "roaming_assistant_6e_rssi",
				"roaming_assistant_na_enabled", "roaming_assistant_na_rssi", "wpa_enc", "wpa_mode", "wpa3_enhanced_192",
				"wpa3_fast_roaming", "schedule.start_hour", "schedule.start_minute",
			},
		},
		{
			"unifi_setting", 2, `{"mgmt":{"ssh":{"auth_password_enabled":true,"keys":[{"name":"k","type":"ssh-ed25519"}]}},
			"syslog":{"netconsole":{"enabled":true,"host":"h","port":1},"this_controller":{"enabled":true,"encrypted_only":true}},
			"usg":{"geo_ip_filtering":{"block":"block"},"offload":{"sch":true},"tcp":{"close_timeout":"10s"},"udp":{"other_timeout":"30s"},"upnp":{"nat_pmp_enabled":true}},
			"ips":{"suppression":{"alerts":[{"id":1}],"whitelist":[{"direction":"src","mode":"ip","value":"10.0.0.1"}]}},
			"mdns":{"predefined_services":["printers"]},
			"etherlighting":{"network_overrides":[{"network":"n","color":"ff0000"}],"speed_overrides":[{"speed":"GbE","color":"00ff00"}]}}`,
			[]string{
				"mgmt.ssh_auth_password_enabled", "mgmt.ssh_keys.name", "syslog.netconsole_enabled", "syslog.netconsole_host",
				"syslog.netconsole_port", "syslog.this_controller", "syslog.this_controller_encrypted_only",
				"usg.geo_ip_filtering_block", "usg.offload_sch", "usg.tcp_close_timeout", "usg.udp_other_timeout",
				"usg.upnp_nat_pmp_enabled", "ips.suppression_alerts.id", "ips.suppression_whitelist.value",
				"mdns.predefined_services.code", "ether_lighting.network_overrides.key",
				"ether_lighting.network_overrides.raw_color_hex", "ether_lighting.speed_overrides.key",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.typeName, func(t *testing.T) {
			r := newWireResource(t, "http://127.0.0.1:1", c.typeName)
			loadState(t, r, communityInstance{SchemaVersion: c.version, Attributes: json.RawMessage(c.state), IdentitySchemaVersion: 2})
			for _, at := range c.want {
				if !hasValue(t, r.state, strings.Split(at, ".")) {
					t.Errorf("%s was dropped", at)
				}
			}
		})
	}
}

// hasValue follows names through objects, taking the first element of a list.
func hasValue(t *testing.T, value tftypes.Value, names []string) bool {
	t.Helper()
	if value.IsNull() {
		return false
	}
	var list []tftypes.Value
	if value.As(&list) == nil && len(names) > 0 {
		return len(list) > 0 && hasValue(t, list[0], names)
	}
	if len(names) == 0 {
		return true
	}
	return hasValue(t, members(t, value)[names[0]], names[1:])
}

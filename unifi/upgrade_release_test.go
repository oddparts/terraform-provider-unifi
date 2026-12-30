package unifi

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
)

// upgradeSources are the releases whose state this build must plan empty
// against. The registry names the latest version, so a release needs no edit.
var upgradeSources = []struct{ test, namespace string }{
	{"previous_release", "oddparts"},
	{"ubiquiti_community", "ubiquiti-community"},
}

type upgradeCase struct {
	// name is the resource type without "unifi_"; the object is <type>.test.
	name string
	// config holds %s where the changed value goes. Against the community
	// provider it may only use attributes both schemas share.
	config string
	// community creates the object where the two schemas differ.
	community string
	// before and after are HCL values; both empty when nothing can change.
	before, after string
	// oursOnly marks a type with no ubiquiti-community/unifi state to take over.
	oursOnly bool
	// servedAs is the SDK type to skip on when a release stops serving it.
	servedAs string
	// macEnv names the adopted device the config needs, passed as %[2]q.
	macEnv string
}

// unifi_power_supervisor is missing: it needs a device powered from a PoE
// port, which no test controller has.
var upgradeCases = []upgradeCase{
	{name: "account", before: `"tfacc-up-account"`, after: `"tfacc-up-account-2"`, config: `
resource "unifi_account" "test" {
  name     = %s
  password = "tfacc-up-password"
}`},
	{name: "ap_group", before: `"tfacc-up-apgroup"`, after: `"tfacc-up-apgroup-2"`, config: `
resource "unifi_ap_group" "test" {
  name        = %s
  device_macs = []
}`},
	{name: "bgp", before: `"tfacc upgrade"`, after: `"tfacc upgrade changed"`, config: `
resource "unifi_bgp" "test" {
  config      = "router bgp 65001\n neighbor 192.168.1.1 remote-as 65002"
  description = %s
  enabled     = true
}`},
	{name: "client", before: `"tfacc-up-client"`, after: `"tfacc-up-client-2"`, config: `
resource "unifi_client" "test" {
  name = %s
  mac  = "01:23:45:67:89:d1"
  note = "upgrade test"
}`},
	{name: "client_qos_rate", before: `"tfacc-up-qos"`, after: `"tfacc-up-qos-2"`, config: `
resource "unifi_client_qos_rate" "test" {
  name = %s
}`},
	{name: "content_filtering", oursOnly: true, before: `"tfacc-up-filter"`, after: `"tfacc-up-filter-2"`, config: `
resource "unifi_network" "dependency" {
  name   = "tfacc-up-filter-net"
  subnet = "10.231.1.1/24"
  vlan   = 331
}

resource "unifi_content_filtering" "test" {
  name        = %s
  enabled     = true
  categories  = ["ADULT"]
  network_ids = [unifi_network.dependency.id]
  schedule = {
    mode = "ALWAYS"
  }
}`},
	{name: "device", macEnv: acctestenv.EnvAccDeviceMAC, before: `"tfacc-up-device"`, after: `"tfacc-up-device-2"`, config: `
resource "unifi_device" "test" {
  mac               = %[2]q
  name              = %[1]s
  allow_adoption    = true
  forget_on_destroy = false

  port_override {
    index = 1
    name  = "tfacc-up-port"
  }
}`},
	{name: "dhcp_option", oursOnly: true, before: `"tfacc-up-option"`, after: `"tfacc-up-option-2"`, config: `
resource "unifi_dhcp_option" "test" {
  name = %s
  code = "101"
  type = "text"
}`},
	{name: "dns_record", before: `"10.231.2.10"`, after: `"10.231.2.11"`, config: `
resource "unifi_dns_record" "test" {
  name        = "tfacc-up.example.com"
  enabled     = true
  record_type = "A"
  ttl         = "5m0s"
  value       = %s
}`},
	{name: "dpi_app", oursOnly: true, servedAs: "DpiApp", before: `"tfacc-up-dpiapp"`, after: `"tfacc-up-dpiapp-2"`, config: `
resource "unifi_dpi_app" "test" {
  name    = %s
  enabled = true
  log     = false
  blocked = true
  cats    = [4]
}`},
	{name: "dpi_group", oursOnly: true, servedAs: "DpiGroup", before: `"tfacc-up-dpigroup"`, after: `"tfacc-up-dpigroup-2"`, config: `
resource "unifi_dpi_group" "test" {
  name    = %s
  enabled = true
}`},
	{name: "dynamic_dns", before: `"tfacc-up-user"`, after: `"tfacc-up-user-2"`, config: `
resource "unifi_dynamic_dns" "test" {
  service   = "dyndns"
  host_name = "tfacc-up.example.com"
  server    = "dyndns.example.com"
  login     = %s
  password  = "password"
}`},
	{name: "firewall_group", before: `"10.231.3.10"`, after: `"10.231.3.11"`, config: `
resource "unifi_firewall_group" "test" {
  name    = "tfacc-up-group"
  type    = "address-group"
  members = [%s, "10.231.3.20"]
}`},
	{name: "firewall_policy", before: `"upgrade test"`, after: `"upgrade test changed"`, config: `
resource "unifi_firewall_zone" "source" {
  name        = "tfacc-up-policy-source"
  network_ids = []
}

resource "unifi_firewall_zone" "destination" {
  name        = "tfacc-up-policy-destination"
  network_ids = []
}

resource "unifi_firewall_policy" "test" {
  name        = "tfacc-up-policy"
  action      = "BLOCK"
  protocol    = "tcp"
  description = %s
  enabled     = false

  source = {
    zone_id         = unifi_firewall_zone.source.id
    matching_target = "ANY"
  }

  destination = {
    zone_id            = unifi_firewall_zone.destination.id
    matching_target    = "ANY"
    port               = "65535"
    port_matching_type = "SPECIFIC"
  }
}`},
	{name: "firewall_policy_order", before: `[unifi_firewall_policy.a.id, unifi_firewall_policy.b.id]`, after: `[unifi_firewall_policy.b.id, unifi_firewall_policy.a.id]`, config: `
resource "unifi_firewall_zone" "dependency" {
  name = "tfacc-up-order-zone"
}

resource "unifi_firewall_policy" "a" {
  name        = "tfacc-up-order-a"
  action      = "BLOCK"
  source      = { zone_id = unifi_firewall_zone.dependency.id, matching_target = "ANY" }
  destination = { zone_id = unifi_firewall_zone.dependency.id, matching_target = "ANY" }
}

resource "unifi_firewall_policy" "b" {
  name        = "tfacc-up-order-b"
  action      = "BLOCK"
  source      = { zone_id = unifi_firewall_zone.dependency.id, matching_target = "ANY" }
  destination = { zone_id = unifi_firewall_zone.dependency.id, matching_target = "ANY" }
}

resource "unifi_firewall_policy_order" "test" {
  source_zone_id        = unifi_firewall_zone.dependency.id
  destination_zone_id   = unifi_firewall_zone.dependency.id
  before_predefined_ids = %s
}`},
	{name: "firewall_rule", servedAs: "FirewallRule", before: `"tfacc-up-rule"`, after: `"tfacc-up-rule-2"`, community: `
resource "unifi_firewall_rule" "test" {
  name       = %s
  action     = "drop"
  ruleset    = "LAN_IN"
  rule_index = 2031
  protocol   = "tcp"
  source     = { address = "10.231.3.30" }
}`, config: `
resource "unifi_firewall_rule" "test" {
  name        = %s
  action      = "drop"
  ruleset     = "LAN_IN"
  rule_index  = 2031
  protocol    = "tcp"
  src_address = "10.231.3.30"
}`},
	{name: "firewall_zone", before: `"tfacc-up-zone"`, after: `"tfacc-up-zone-2"`, config: `
resource "unifi_network" "dependency" {
  name   = "tfacc-up-zone-net"
  subnet = "10.231.4.1/24"
  vlan   = 334
  # A zone claiming the network makes the controller set this.
  setting_preference = "manual"
}

resource "unifi_firewall_zone" "test" {
  name        = %s
  network_ids = [unifi_network.dependency.id]
}`},
	{name: "global_config_network", oursOnly: true, config: `
resource "unifi_global_config_network" "test" {}`},
	{name: "hotspot_op", oursOnly: true, before: `"front desk"`, after: `"back office"`, config: `
resource "unifi_hotspot_op" "test" {
  name     = "tfacc-up-operator"
  password = "tfacc-up-password"
  note     = %s
}`},
	{name: "hotspot_package", oursOnly: true, before: `24`, after: `48`, config: `
resource "unifi_hotspot_package" "test" {
  name                   = "tfacc-up-package"
  trial_duration_minutes = 120
  trial_reset            = %s
  limit_overwrite        = true
  limit_down             = 2048
  limit_up               = 1024
  limit_quota            = 500
}`},
	{name: "nat", before: `"tfacc-up-nat"`, after: `"tfacc-up-nat-2"`, config: `
resource "unifi_wan" "dependency" {
  name    = "tfacc-up-nat-wan"
  type    = "dhcp"
  enabled = true
}

resource "unifi_nat" "test" {
  description   = %s
  type          = "MASQUERADE"
  out_interface = unifi_wan.dependency.id
  protocol      = "all"
  rule_index    = 4231

  source_filter = {
    filter_type = "NONE"
  }

  destination_filter = {
    filter_type = "NONE"
  }
}`},
	{name: "network", before: `"tfacc-up-network"`, after: `"tfacc-up-network-2"`, config: `
resource "unifi_network" "test" {
  name    = %s
  subnet  = "10.231.5.1/24"
  vlan    = 335
  enabled = true

  dhcp_server = {
    enabled = true
    start   = "10.231.5.10"
    stop    = "10.231.5.200"
  }
}`},
	{name: "ospf_router", oursOnly: true, before: `false`, after: `true`, config: `
resource "unifi_network" "dependency" {
  name   = "tfacc-up-ospf-net"
  subnet = "10.231.6.1/24"
  vlan   = 336
}

resource "unifi_ospf_router" "test" {
  router_id              = "10.231.6.1"
  announce_default_route = %s

  areas = [{
    area_id     = "0.0.0.0"
    name        = "backbone"
    area_type   = "normal"
    network_ids = [unifi_network.dependency.id]
  }]
}`},
	{name: "port_forward", before: `"tfacc-up-forward"`, after: `"tfacc-up-forward-2"`, config: `
resource "unifi_port_forward" "test" {
  name     = %s
  protocol = "tcp"

  wan = {
    port = "8531"
  }

  forward = {
    ip   = "192.168.1.31"
    port = "8531"
  }
}`},
	{name: "port_profile", before: `"tfacc-up-profile"`, after: `"tfacc-up-profile-2"`, config: `
resource "unifi_port_profile" "test" {
  name    = %s
  autoneg = true
  op_mode = "switch"
}`},
	{name: "qos_rule", oursOnly: true, before: `"tfacc-up-qosrule"`, after: `"tfacc-up-qosrule-2"`, config: `
resource "unifi_qos_rule" "test" {
  name                = %s
  objective           = "LIMIT"
  download_limit_kbps = 10000
  source              = { matching_target = "ANY" }
  destination         = { matching_target = "ANY" }
}`},
	{name: "acl_rule", before: `"tfacc-up-aclrule"`, after: `"tfacc-up-aclrule-2"`, config: `
resource "unifi_network" "dependency" {
  name   = "tfacc-up-acl-net"
  subnet = "10.231.23.1/24"
  vlan   = 343
}

resource "unifi_acl_rule" "test" {
  name   = %s
  type   = "IPV4"
  action = "BLOCK"
  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.dependency.id]
  }
  destination = {
    type = "IP_OR_SUBNET"
    ips  = ["192.0.2.0/24"]
  }
}`},
	{name: "wan_sla", oursOnly: true, before: `"tfacc-up-wansla"`, after: `"tfacc-up-wansla-2"`, config: `
resource "unifi_wan_sla" "test" {
  name                = %s
  monitor_health_type = "ALL"
  monitors = [{
    type        = "ICMP"
    target      = "192.0.2.1"
    interval    = 10
    time_period = 60
    alert       = { threshold_policy = "any", loss_threshold = 5 }
  }]
}`},
	{name: "radius_profile", before: `"tfacc-up-radius"`, after: `"tfacc-up-radius-2"`, config: `
resource "unifi_radius_profile" "test" {
  name = %s
}`},
	{name: "radius_user", before: `"tfacc-up-radius-user"`, after: `"tfacc-up-radius-user-2"`, config: `
resource "unifi_radius_user" "test" {
  name     = %s
  password = "tfacc-up-password"
}`},
	{name: "schedule_task", oursOnly: true, macEnv: acctestenv.EnvAccAPMAC, before: `"tfacc-up-task"`, after: `"tfacc-up-task-2"`, config: `
resource "unifi_schedule_task" "test" {
  name              = %[1]s
  cron_expr         = "0 4 * * 0"
  execute_only_once = false
  upgrade_targets   = [{ mac = %[2]q }]
}`},
	{name: "setting", before: `true`, after: `false`, community: `
resource "unifi_setting" "test" {
  mgmt = {
    ssh = { enabled = %s }
  }
}`, config: `
resource "unifi_setting" "test" {
  mgmt = {
    ssh_enabled = %s
  }
}`},
	{name: "site", before: `"tfacc-up-site"`, after: `"tfacc-up-site-2"`, config: `
resource "unifi_site" "test" {
  description = %s
}`},
	{name: "site_to_site_vpn", before: `"tfacc-up-s2s"`, after: `"tfacc-up-s2s-2"`, config: `
resource "unifi_site_to_site_vpn" "test" {
  name           = %s
  peer_ip        = "203.0.113.31"
  pre_shared_key = "tf-acc-psk-not-a-real-secret"
  remote_subnets = ["10.232.0.0/24"]
}`},
	{name: "static_route", before: `"tfacc-up-route"`, after: `"tfacc-up-route-2"`, config: `
resource "unifi_static_route" "test" {
  name     = %s
  network  = "10.233.0.0/24"
  type     = "nexthop-route"
  distance = 1
  next_hop = "192.168.1.1"
}`},
	{name: "traffic_route", before: `"tfacc-up-traffic"`, after: `"tfacc-up-traffic-2"`, config: `
data "unifi_network" "default" {
  name = "Default"
}

resource "unifi_traffic_route" "test" {
  description = %s
  enabled     = true
  next_hop    = "192.168.1.1"
  network_id  = data.unifi_network.default.id
  destination = {
    ip = [{ address = "10.234.0.2" }]
  }
  kill_switch_enabled = false
}`},
	{name: "vpn_client", before: `"tfacc-up-vpnclient"`, after: `"tfacc-up-vpnclient-2"`, config: `
resource "unifi_vpn_client" "test" {
  name          = %s
  enabled       = false
  subnet        = "10.231.7.2/24"
  default_route = false
  pull_dns      = false

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    interface   = "wan"
    dns_servers = ["8.8.8.8"]

    peer = {
      ip         = "192.0.2.1"
      port       = 51820
      public_key = "7B+2Z3odPbDNsfVr+F8invj6/mBKLVaolOHXZoCaBA0="
    }
  }
}`},
	{name: "vpn_server", before: `"tfacc-up-vpnserver"`, after: `"tfacc-up-vpnserver-2"`, config: `
resource "unifi_vpn_server" "test" {
  name   = %s
  subnet = "10.231.8.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51831
  }
}`},
	{name: "wan", before: `"tfacc-up-wan"`, after: `"tfacc-up-wan-2"`, config: `
resource "unifi_wan" "test" {
  name    = %s
  type    = "dhcp"
  enabled = true
}`},
	{name: "wireguard_peer", before: `"tfacc-up-peer"`, after: `"tfacc-up-peer-2"`, config: `
resource "unifi_vpn_server" "dependency" {
  name   = "tfacc-up-peer-server"
  subnet = "10.231.9.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51832
  }
}

resource "unifi_wireguard_peer" "test" {
  network_id   = unifi_vpn_server.dependency.id
  name         = %s
  interface_ip = "10.231.9.10"
  public_key   = "ZmFrZS10ZXN0LXdpcmVndWFyZC1wdWJrZXkAAAAAAAA="
}`},
	{name: "wlan", before: `"tfacc-up-wlan"`, after: `"tfacc-up-wlan-2"`, community: `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}

# Their release fails after the apply unless the AP groups are named.
data "unifi_ap_group" "default" {
  name = "All APs"
}

resource "unifi_wlan" "test" {
  name          = %s
  security      = "wpapsk"
  passphrase    = "tfacc-up-passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
  ap_group      = { ids = [data.unifi_ap_group.default.id] }
  mac_filter = {
    enabled = true
    policy  = "allow"
    list    = ["00:11:22:33:44:55"]
  }
}`, config: `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}

resource "unifi_wlan" "test" {
  name          = %s
  security      = "wpapsk"
  passphrase    = "tfacc-up-passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
  mac_filter = {
    enabled = true
    policy  = "allow"
    list    = ["00:11:22:33:44:55"]
  }
}`},
	{name: "wlan_group", oursOnly: true, servedAs: "WLANGroup", before: `"tfacc-up-wlangroup"`, after: `"tfacc-up-wlangroup-2"`, config: `
resource "unifi_wlan_group" "test" {
  name = %s
}`},
}

func (c upgradeCase) render(config, value, mac string) string {
	switch {
	case c.macEnv != "":
		return fmt.Sprintf(config, value, mac)
	case value == "":
		return config
	}
	return fmt.Sprintf(config, value)
}

func TestAccUpgradeFromRelease(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	releases := mirrorReleases(t)
	served := map[string]map[string]bool{}
	for source, release := range releases {
		served[source] = releaseServes(t, release)
	}
	for _, c := range upgradeCases {
		t.Run(c.name, func(t *testing.T) {
			if c.servedAs != "" {
				skipUnlessServed(t, c.servedAs)
			}
			mac := os.Getenv(c.macEnv)
			if c.macEnv != "" && mac == "" {
				t.Skipf("%s not set", c.macEnv)
			}
			if c.name == "bgp" && !testAccSiteHasBGPGateway(t) {
				t.Skip("the site has no BGP gateway, so BGP cannot be created")
			}
			// The released provider deletes the primary WAN it adopted.
			if strings.Contains(c.config, `resource "unifi_wan"`) {
				testAccRestoreDefaultWAN(t)
			}
			for _, source := range upgradeSources {
				if c.oursOnly && source.namespace == "ubiquiti-community" {
					continue
				}
				t.Run(source.test, func(t *testing.T) {
					// No state to upgrade from a release without the type.
					if release := releases[source.test]; !served[source.test]["unifi_"+c.name] {
						t.Skipf("%s %s has no unifi_%s", release.Source, release.VersionConstraint, c.name)
					}
					community := source.namespace == "ubiquiti-community"
					// Their release waits for Connected after every device update.
					if community && c.name == "device" && !testAccDeviceConnected(t, mac) {
						t.Skip("ubiquiti-community cannot manage an offline device")
					}
					created := c.config
					if community && c.community != "" {
						created = c.community
					}
					testUpgrade(t, c, created, mac, releases[source.test])
				})
			}
		})
	}
}

func testAccDeviceConnected(t *testing.T, mac string) bool {
	t.Helper()
	base, client := rawWireSession(t)
	path := "/api/s/" + testAccDeviceSite() + "/stat/device"
	devices, ok := rawDocuments(t, base, client, path)
	if !ok {
		t.Fatalf("GET %s failed", path)
	}
	return slices.ContainsFunc(devices, func(device map[string]any) bool {
		return device["mac"] == mac && device["state"] == float64(ui.DeviceStateConnected)
	})
}

func testUpgrade(t *testing.T, c upgradeCase, created, mac string, release resource.ExternalProvider) {
	t.Logf("state written by %s %s", release.Source, release.VersionConstraint)
	released := map[string]resource.ExternalProvider{"unifi": release}
	unchanged := []plancheck.PlanCheck{expectNoChanges{}}
	steps := []resource.TestStep{
		{
			ExternalProviders: released,
			Config:            c.render(created, c.before, mac),
			// Failing here leaves the release in place to destroy what it made.
			ConfigStateChecks: []statecheck.StateCheck{readableState{}},
			// Names the attributes when the release itself does not settle.
			ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: unchanged},
		},
		{
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			Config:                   c.render(c.config, c.before, mac),
			ConfigPlanChecks:         resource.ConfigPlanChecks{PreApply: unchanged},
		},
	}
	if c.after != "" {
		steps = append(steps, resource.TestStep{
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			Config:                   c.render(c.config, c.after, mac),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_"+c.name+".test", plancheck.ResourceActionUpdate),
				},
				PostApplyPostRefresh: unchanged,
			},
		})
	}
	resource.Test(t, resource.TestCase{Steps: steps})
}

// readableState fails on state this build refuses to load: Terraform rejects a
// schema or identity version above the provider's own.
type readableState struct{}

func (readableState) CheckState(ctx context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	server, err := providerserver.NewProtocol6WithError(New())()
	if err != nil {
		resp.Error = err
		return
	}
	served, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		resp.Error = err
		return
	}
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		resp.Error = err
		return
	}
	var newer []string
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Mode != "managed" {
			continue
		}
		schema, ok := served.ResourceSchemas[r.Type]
		if !ok {
			newer = append(newer, r.Address+": this build does not serve "+r.Type)
			continue
		}
		if int64(r.SchemaVersion) > schema.Version {
			newer = append(newer, fmt.Sprintf("%s: state has schema version %d, this build reads up to %d",
				r.Address, r.SchemaVersion, schema.Version))
		}
		if identity := identities.IdentitySchemas[r.Type]; identity != nil && r.IdentitySchemaVersion != nil &&
			int64(*r.IdentitySchemaVersion) > identity.Version {
			newer = append(newer, fmt.Sprintf("%s: state has identity schema version %d, this build reads up to %d",
				r.Address, *r.IdentitySchemaVersion, identity.Version))
		}
	}
	if len(newer) > 0 {
		resp.Error = fmt.Errorf("this build cannot load the release's state:\n%s", strings.Join(newer, "\n"))
	}
}

// mirrorReleases downloads the newest release of each source once and points
// terraform init at the copies, so an outage cannot fail one subtest after another.
func mirrorReleases(t *testing.T) map[string]resource.ExternalProvider {
	t.Helper()
	dir := t.TempDir()
	releases := map[string]resource.ExternalProvider{}
	var mirrored []string
	for _, source := range upgradeSources {
		api := "https://registry.terraform.io/v1/providers/" + source.namespace + "/unifi"
		var latest struct {
			Version string `json:"version"`
		}
		fetchJSON(t, api, &latest)
		var download struct {
			Filename string `json:"filename"`
			URL      string `json:"download_url"`
			SHA256   string `json:"shasum"`
		}
		fetchJSON(t, api+"/"+latest.Version+"/download/"+runtime.GOOS+"/"+runtime.GOARCH, &download)

		archive := fetch(t, download.URL)
		if sum := fmt.Sprintf("%x", sha256.Sum256(archive)); sum != download.SHA256 {
			t.Fatalf("%s has sha256 %s, the registry says %s", download.URL, sum, download.SHA256)
		}
		address := "registry.terraform.io/" + source.namespace + "/unifi"
		target := filepath.Join(dir, address, filepath.Base(download.Filename))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, archive, 0o600); err != nil {
			t.Fatal(err)
		}
		mirrored = append(mirrored, strconv.Quote(address))
		releases[source.test] = resource.ExternalProvider{Source: address, VersionConstraint: latest.Version}
	}

	config := filepath.Join(dir, "terraform.rc")
	list := strings.Join(mirrored, ", ")
	content := fmt.Sprintf(`provider_installation {
  filesystem_mirror {
    path    = %q
    include = [%s]
  }
  direct {
    exclude = [%s]
  }
}
`, dir, list, list)
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TF_CLI_CONFIG_FILE", config)
	return releases
}

// releaseServes asks terraform for the release's own schema.
func releaseServes(t *testing.T, release resource.ExternalProvider) map[string]bool {
	t.Helper()
	dir := t.TempDir()
	config := fmt.Sprintf("terraform {\n  required_providers {\n    unifi = {\n"+
		"      source  = %q\n      version = %q\n    }\n  }\n}\n", release.Source, release.VersionConstraint)
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	terraform := func(args ...string) []byte {
		command := exec.CommandContext(t.Context(), cmp.Or(os.Getenv("TF_ACC_TERRAFORM_PATH"), "terraform"), args...)
		command.Dir = dir
		var stderr bytes.Buffer
		command.Stderr = &stderr
		out, err := command.Output()
		if err != nil {
			t.Fatalf("terraform %s: %v\n%s", strings.Join(args, " "), err, &stderr)
		}
		return out
	}
	terraform("init", "-input=false")
	types, err := schemaResourceTypes(terraform("providers", "schema", "-json"), release.Source)
	if err != nil {
		t.Fatalf("read the schema of %s: %v", release.Source, err)
	}
	return types
}

// schemaResourceTypes reads `terraform providers schema -json`.
func schemaResourceTypes(schema []byte, source string) (map[string]bool, error) {
	var parsed struct {
		Providers map[string]struct {
			Resources map[string]json.RawMessage `json:"resource_schemas"`
		} `json:"provider_schemas"`
	}
	if err := json.Unmarshal(schema, &parsed); err != nil {
		return nil, err
	}
	types := map[string]bool{}
	for name := range parsed.Providers[source].Resources {
		types[name] = true
	}
	if len(types) == 0 {
		return nil, fmt.Errorf("no resources for %s", source)
	}
	return types, nil
}

func fetchJSON(t *testing.T, url string, into any) {
	t.Helper()
	if err := json.Unmarshal(fetch(t, url), into); err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
}

// fetch gets url, waiting out a failing network for a few minutes.
func fetch(t *testing.T, url string) []byte {
	t.Helper()
	var err error
	for attempt := range 6 {
		time.Sleep(time.Duration(attempt) * 10 * time.Second)
		var body []byte
		if body, err = get(url); err == nil {
			return body
		}
		t.Logf("GET %s: %v", url, err)
	}
	t.Fatalf("GET %s: %v", url, err)
	return nil
}

func get(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// expectNoChanges is plancheck.ExpectEmptyPlan that also says which
// attributes of which resource differ.
type expectNoChanges struct{}

func (expectNoChanges) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	var found []string
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Change.Actions.NoOp() {
			continue
		}
		found = append(found, fmt.Sprintf("%s: %v", rc.Address, rc.Change.Actions))
		found = append(found, planDiff("", rc.Change.Before, rc.Change.After, rc.Change.AfterUnknown)...)
	}
	if len(found) > 0 {
		resp.Error = fmt.Errorf("expected an empty plan:\n%s", strings.Join(found, "\n"))
	}
}

// planDiff lists the paths where a planned change differs. Never values: the
// report reaches job logs, and any of them may hold a secret.
func planDiff(path string, before, after, unknown any) []string {
	if unknown != true {
		b, bok := before.(map[string]any)
		a, aok := after.(map[string]any)
		u, uok := unknown.(map[string]any)
		if bok && (aok || uok) {
			keys := slices.Collect(maps.Keys(b))
			keys = slices.AppendSeq(keys, maps.Keys(a))
			keys = slices.AppendSeq(keys, maps.Keys(u))
			slices.Sort(keys)
			var out []string
			for _, k := range slices.Compact(keys) {
				out = append(out, planDiff(strings.TrimPrefix(path+"."+k, "."), b[k], a[k], u[k])...)
			}
			return out
		}
		bl, bok := before.([]any)
		al, aok := after.([]any)
		if bok && aok && len(bl) == len(al) {
			var out []string
			for i := range bl {
				out = append(out, planDiff(fmt.Sprintf("%s[%d]", path, i), bl[i], al[i], element(unknown, i))...)
			}
			return out
		}
		if reflect.DeepEqual(before, after) {
			return nil
		}
		return []string{fmt.Sprintf("  %s: differs", path)}
	}
	return []string{fmt.Sprintf("  %s: (known after apply)", path)}
}

func element(v any, i int) any {
	l, ok := v.([]any)
	if !ok || i >= len(l) {
		return v
	}
	return l[i]
}

// TestUpgradeCasesCoverEveryResource makes a new resource add its case.
func TestUpgradeCasesCoverEveryResource(t *testing.T) {
	want := servedManagedTypes(context.Background(), t)
	delete(want, "unifi_power_supervisor")
	for _, c := range upgradeCases {
		if !want["unifi_"+c.name] {
			t.Errorf("case %q names no served resource, or repeats one", c.name)
		}
		delete(want, "unifi_"+c.name)
	}
	if len(want) > 0 {
		t.Errorf("no upgrade case for %v", slices.Sorted(maps.Keys(want)))
	}
}

// Plan diffs reach job logs, so they name what differs and never show it.
func TestPlanDiffShowsNoValues(t *testing.T) {
	const secret = "tfacc-sentinel-secret"
	server := map[string]any{"ip": "192.0.2.1", "secret": secret}
	for name, c := range map[string]struct{ before, after, unknown any }{
		"removed object": {map[string]any{"server": server}, map[string]any{}, false},
		"shorter list":   {map[string]any{"server": []any{server}}, map[string]any{"server": []any{}}, false},
		"unknown parent": {map[string]any{"server": server}, map[string]any{}, map[string]any{"server": true}},
		"changed leaf":   {map[string]any{"server": secret}, map[string]any{"server": "other"}, false},
	} {
		got := strings.Join(planDiff("", c.before, c.after, c.unknown), "\n")
		if !strings.Contains(got, "server") || strings.Contains(got, secret) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestSchemaResourceTypes(t *testing.T) {
	const source = "registry.terraform.io/oddparts/unifi"
	types, err := schemaResourceTypes([]byte(`{"provider_schemas":{"`+source+`":`+
		`{"resource_schemas":{"unifi_qos_rule":{}}}}}`), source)
	if err != nil || !types["unifi_qos_rule"] || types["unifi_wan_sla"] {
		t.Errorf("types %v: %v", types, err)
	}
	if _, err := schemaResourceTypes([]byte(`{}`), source); err == nil {
		t.Error("a schema without the provider lists no error")
	}
}

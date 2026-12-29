//go:build acceptance

package unifi

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/livetest"
	ui "oddparts.dev/go-unifi/unifi"
)

// The objects a Network 11 upgrade re-keys, each through a different path:
// networks answer their old id under the new one, a client's network
// reference is rewritten by the migration, and WireGuard peers, DNS records,
// firewall zones and policies re-home through their Rehome hooks.
const network11UpgradeConfig = `
variable "api_url" { type = string }
variable "api_key" { type = string }

provider "unifi" {
  api_url        = var.api_url
  api_key        = var.api_key
  allow_insecure = true
}

resource "unifi_network" "iot" {
  name   = "tfacc-n11-iot"
  subnet = "10.77.0.1/24"
  vlan   = 77
}

resource "unifi_port_profile" "cams" {
  name = "tfacc-n11-cams"
}

resource "unifi_client_qos_rate" "slow" {
  name              = "tfacc-n11-slow"
  qos_rate_max_down = 1000
  qos_rate_max_up   = 1000
}

resource "unifi_dns_record" "nas" {
  name        = "nas.tfacc.lan"
  record_type = "A"
  value       = "10.77.0.20"
}

resource "unifi_client" "cam" {
  mac        = "02:00:00:77:00:50"
  name       = "tfacc-n11-cam"
  network_id = unifi_network.iot.id
  fixed_ip   = "10.77.0.50"
}

resource "unifi_vpn_server" "wg" {
  name      = "tfacc-n11-wg"
  subnet    = "10.100.0.1/24"
  wireguard = { port = 51820 }
}

resource "unifi_wireguard_peer" "a" {
  network_id   = unifi_vpn_server.wg.id
  name         = "peer-a"
  interface_ip = "10.100.0.10"
  public_key   = "dGZhY2MtbjExLXBlZXItYS1wdWJsaWMta2V5LTAwMDA="
}

resource "unifi_wireguard_peer" "b" {
  network_id   = unifi_vpn_server.wg.id
  name         = "peer-b"
  interface_ip = "10.100.0.11"
  public_key   = "dGZhY2MtbjExLXBlZXItYi1wdWJsaWMta2V5LTAwMDA="
}

resource "unifi_firewall_zone" "a" { name = "tfacc-n11-a" }
resource "unifi_firewall_zone" "b" { name = "tfacc-n11-b" }

# One name throughout, so only the zones and the index tell these apart.
resource "unifi_firewall_policy" "ab" {
  name        = "tfacc-n11-block"
  action      = "BLOCK"
  source      = { zone_id = unifi_firewall_zone.a.id, matching_target = "ANY" }
  destination = { zone_id = unifi_firewall_zone.b.id, matching_target = "ANY" }
}

resource "unifi_firewall_policy" "ab_second" {
  name        = "tfacc-n11-block"
  action      = "BLOCK"
  protocol    = "tcp"
  source      = { zone_id = unifi_firewall_zone.a.id, matching_target = "ANY" }
  destination = { zone_id = unifi_firewall_zone.b.id, matching_target = "ANY" }
  depends_on  = [unifi_firewall_policy.ab]
}

resource "unifi_firewall_policy" "ba" {
  name        = "tfacc-n11-block"
  action      = "BLOCK"
  source      = { zone_id = unifi_firewall_zone.b.id, matching_target = "ANY" }
  destination = { zone_id = unifi_firewall_zone.a.id, matching_target = "ANY" }
}

# Built-in zones are looked up, so nothing maps their old ids.
data "unifi_firewall_zone" "internal" { name = "Internal" }
data "unifi_firewall_zone" "external" { name = "External" }

resource "unifi_firewall_policy" "builtin" {
  name        = "tfacc-n11-builtin"
  action      = "BLOCK"
  source      = { zone_id = data.unifi_firewall_zone.internal.id, matching_target = "ANY" }
  destination = { zone_id = data.unifi_firewall_zone.external.id, matching_target = "ANY" }
}

resource "unifi_firewall_policy_order" "ab" {
  source_zone_id        = unifi_firewall_zone.a.id
  destination_zone_id   = unifi_firewall_zone.b.id
  before_predefined_ids = [unifi_firewall_policy.ab.id, unifi_firewall_policy.ab_second.id]
}

resource "unifi_firewall_policy_order" "builtin" {
  source_zone_id        = data.unifi_firewall_zone.internal.id
  destination_zone_id   = data.unifi_firewall_zone.external.id
  before_predefined_ids = [unifi_firewall_policy.builtin.id]
}
`

// TestAccNetwork11UpgradeRehomesEveryObject builds state on Network 10.6.109,
// upgrades the console in place to 11.1.61, and requires the next refresh
// to move every resource to exactly the UUID the controller's own migration
// recorded for it, with a plan that changes nothing afterwards.
//
// Opt in with UNIFI_TEST_UOS_UPGRADE=1: it boots a UniFi OS console (a
// multi-GB image) and runs for several minutes.
// UNIFI_TEST_UOS_UPGRADE_IMAGE overrides the pinned image.
func TestAccNetwork11UpgradeRehomesEveryObject(t *testing.T) {
	if os.Getenv("UNIFI_TEST_UOS_UPGRADE") != "1" {
		t.Skip("set UNIFI_TEST_UOS_UPGRADE=1 to run the Network 11 upgrade test")
	}
	image := os.Getenv("UNIFI_TEST_UOS_UPGRADE_IMAGE")
	if image == "" {
		image = livetest.DefaultUOSUpgradeImage
	}
	// The boot, then the upgrade and both applies.
	ctx, cancel := context.WithTimeout(context.Background(), livetest.UOSBoot+30*time.Minute)
	defer cancel()
	console, err := livetest.StartUOSConsole(ctx, t.Logf, image)
	t.Cleanup(func() {
		if err := console.Stop(context.Background()); err != nil {
			t.Errorf("stopping the console: %v", err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	client, err := ui.New(ctx, &ui.Config{BaseURL: console.APIURL, APIKey: console.APIKey, AllowInsecure: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.MigrateZoneBasedFirewall(ctx, "default"); err != nil {
		t.Fatalf("turn on the zone-based firewall: %v", err)
	}

	variables := config.Variables{
		"api_url": config.StringVariable(console.APIURL),
		"api_key": config.StringVariable(console.APIKey),
	}
	before := map[string]string{} // address -> id on 10.6.109
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				ConfigVariables: variables,
				Config:          network11UpgradeConfig,
				Check: func(state *terraform.State) error {
					for address, rs := range state.RootModule().Resources {
						before[address] = rs.Primary.ID
					}
					return nil
				},
			},
			{
				PreConfig: func() {
					if err := console.Upgrade(ctx); err != nil {
						t.Fatal(err)
					}
					variables["api_url"] = config.StringVariable(console.APIURL)
					variables["api_key"] = config.StringVariable(console.APIKey)
				},
				ConfigVariables: variables,
				Config:          network11UpgradeConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: func(state *terraform.State) error {
					rows, err := console.IDMapping(ctx)
					if err != nil {
						return err
					}
					t.Logf("the migration recorded %d id mappings", len(rows))
					targets := map[string]string{}
					for _, row := range rows {
						targets[row.Source] = row.Target
					}
					var wrong []string
					for address, oldID := range before {
						want, mapped := targets[oldID]
						// An order's id is its zone pair, which the migration maps by half.
						if from, to, pair := strings.Cut(oldID, ":"); pair {
							want = targets[from] + ":" + targets[to]
							mapped = targets[from] != "" && targets[to] != ""
						}
						if !mapped {
							wrong = append(wrong, fmt.Sprintf("%s: the migration recorded no new id for %s", address, oldID))
							continue
						}
						got := state.RootModule().Resources[address].Primary.ID
						t.Logf("%s: %s -> %s (migration: %s)", address, oldID, got, want)
						if got != want {
							wrong = append(wrong, fmt.Sprintf("%s: id %s, the migration says %s", address, got, want))
						}
					}
					sort.Strings(wrong)
					if len(wrong) > 0 {
						return fmt.Errorf("after the upgrade:\n  %s", fmt.Sprint(wrong))
					}
					return nil
				},
			},
		},
	})
}

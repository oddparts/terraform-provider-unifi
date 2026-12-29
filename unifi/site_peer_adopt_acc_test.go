package unifi

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// Adopting a site must plan nothing and leave the controller as it was:
// ubitofu's rekey re-imports a site it cannot re-home.
func TestAccSiteFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	ctx := context.Background()
	client := testAccRawDeviceClient(t)
	sites, err := client.CreateSite(ctx, "tfacc-adopt-site")
	if err != nil || len(sites) == 0 {
		t.Fatalf("creating the site outside Terraform: %v", err)
	}
	created := sites[0]
	t.Cleanup(func() { _, _ = client.DeleteSite(ctx, created.ID) })
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = unifi_site.adopted
  id = %q
}

resource "unifi_site" "adopted" {
  description = "tfacc-adopt-site"
}
`, created.ID),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_site.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				after, err := client.GetSite(ctx, created.ID)
				if err != nil {
					return err
				}
				if util.OrZero(after.Name) != util.OrZero(created.Name) || util.OrZero(after.Description) != util.OrZero(created.Description) {
					return fmt.Errorf("adopting the site changed it: before %+v, after %+v", created, after)
				}
				return nil
			},
		}},
	})
}

// Adopting a WireGuard peer must plan nothing and leave the controller as it
// was: rekey re-imports a peer it cannot re-home. The peer is created outside
// Terraform with allowed_ips away from its create-time default (empty), then
// imported with a configuration that leaves allowed_ips out.
func TestAccWireGuardPeerFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	ctx := context.Background()
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	const server = `
resource "unifi_vpn_server" "wg" {
  name      = "tfacc-adopt-wg"
  subnet    = "10.102.0.1/24"
  wireguard = { port = 51830 }
}
`
	var serverID string
	var before *unifi.WireGuardPeer
	variables := config.Variables{}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: server,
				Check: func(state *terraform.State) error {
					serverID = state.RootModule().Resources["unifi_vpn_server.wg"].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					peer, err := client.CreateWireGuardPeer(ctx, site, serverID, &unifi.WireGuardPeer{
						Name:        new("tfacc-adopt-peer"),
						InterfaceIP: new("10.102.0.10"),
						PublicKey:   new("dGZhY2MtYWRvcHQtcGVlci1wdWJsaWMta2V5LTAwMDA="),
						AllowedIPs:  []string{"192.168.50.0/24"},
					})
					if err != nil {
						t.Fatalf("creating the peer outside Terraform: %v", err)
					}
					if before, err = client.GetWireGuardPeer(ctx, site, serverID, peer.ID); err != nil {
						t.Fatalf("reading the peer back: %v", err)
					}
					if !reflect.DeepEqual(before.AllowedIPs, []string{"192.168.50.0/24"}) {
						t.Fatalf("the controller did not keep allowed_ips: %v", before.AllowedIPs)
					}
					variables["peer_id"] = config.StringVariable(peer.ID)
				},
				ConfigVariables: variables,
				Config: server + `
variable "peer_id" { type = string }

import {
  to = unifi_wireguard_peer.adopted
  id = "${unifi_vpn_server.wg.id}:${var.peer_id}"
}

resource "unifi_wireguard_peer" "adopted" {
  network_id   = unifi_vpn_server.wg.id
  name         = "tfacc-adopt-peer"
  interface_ip = "10.102.0.10"
  public_key   = "dGZhY2MtYWRvcHQtcGVlci1wdWJsaWMta2V5LTAwMDA="
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("unifi_wireguard_peer.adopted", plancheck.ResourceActionNoop),
					},
				},
				Check: func(*terraform.State) error {
					after, err := client.GetWireGuardPeer(ctx, site, serverID, before.ID)
					if err != nil {
						return err
					}
					if !reflect.DeepEqual(before, after) {
						return fmt.Errorf("adopting the peer changed it:\nbefore %+v\nafter  %+v", before, after)
					}
					return nil
				},
			},
		},
	})
}

package unifi

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
)

// TestAccOspfRouter_basic creates an OSPF router with one backbone area over a
// real network, updates announce_default_route, confirms a clean re-plan, and
// imports by id. router_id, areas and areas[].network_ids are required on
// create -- the behaviour artifact's writes.OSPFRouter -- so the config sets
// all three; a network is created first because network_ids references its id.
func TestAccOspfRouter_basic(t *testing.T) {
	const resourceName = "unifi_ospf_router.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccOspfRouterCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccOspfRouterConfig("10.255.0.1", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "router_id", "10.255.0.1"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "announce_default_route", "false"),
					resource.TestCheckResourceAttr(resourceName, "areas.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "areas.0.area_id", "0.0.0.0"),
					resource.TestCheckResourceAttr(resourceName, "areas.0.name", "backbone"),
					resource.TestCheckResourceAttr(resourceName, "areas.0.network_ids.#", "1"),
					resource.TestCheckResourceAttrPair(
						resourceName, "areas.0.network_ids.0", "unifi_network.ospf", "id"),
				),
			},
			{
				Config: testAccOspfRouterConfig("10.255.0.1", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "announce_default_route", "true"),
					resource.TestCheckResourceAttr(resourceName, "router_id", "10.255.0.1"),
				),
			},
			{
				Config:   testAccOspfRouterConfig("10.255.0.1", true),
				PlanOnly: true,
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccOspfRouter_keepsKeys sets a key as the UI does. The controller must
// show it to an administrator, as an update sends back what it shows.
func TestAccOspfRouter_keepsKeys(t *testing.T) {
	const key = "tfacc-ospf"
	ctx := context.Background()
	config := func(authentication string, cost int) string {
		return testAccOspfRouterInterfaceConfig("10.255.0.2", fmt.Sprintf(`
  interfaces = [{
    network_id          = unifi_network.ospf.id
    authentication_type = %q
    cost                = %d
    priority            = 1
    hello_interval      = 10
    dead_interval       = 40
  }]`, authentication, cost))
	}
	shown := func(set bool) error {
		client, err := testAccOspfRouterRawClient(ctx)
		if err != nil {
			return err
		}
		routers, err := client.ListOSPFRouter(ctx, "default")
		if err != nil {
			return err
		}
		for _, router := range routers {
			if set && len(router.Interfaces) == 1 {
				router.Interfaces[0].AuthenticationType = new("plain_text")
				router.Interfaces[0].PlainTextAuthenticationKey = new(key)
				patch := &ui.OSPFRouterPatch{Interfaces: ui.SetSlice(router.Interfaces)}
				if _, err := client.PatchOSPFRouter(ctx, "default", router.ID, patch); err != nil {
					return err
				}
			}
			held, err := client.GetOSPFRouter(ctx, "default", router.ID)
			if err != nil {
				return err
			}
			if len(held.Interfaces) != 1 || held.Interfaces[0].PlainTextAuthenticationKey == nil ||
				*held.Interfaces[0].PlainTextAuthenticationKey != key {
				return fmt.Errorf("the controller does not show the key of router %s", router.ID)
			}
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccOspfRouterCheckDestroy,
		Steps: []resource.TestStep{
			// The controller refuses plain_text before the interface has a key.
			{Config: config("off", 10)},
			{
				PreConfig: func() {
					if err := shown(true); err != nil {
						t.Fatal(err)
					}
				},
				Config: config("plain_text", 20),
				Check:  func(*terraform.State) error { return shown(false) },
			},
		},
	})
}

func testAccOspfRouterCheckDestroy(state *terraform.State) error {
	ctx := context.Background()
	client, err := testAccOspfRouterRawClient(ctx)
	if err != nil {
		return err
	}

	for _, rs := range state.RootModule().Resources {
		if rs.Type != "unifi_ospf_router" {
			continue
		}
		site := rs.Primary.Attributes["site"]
		if site == "" {
			site = "default"
		}
		if _, err := client.GetOSPFRouter(ctx, site, rs.Primary.ID); err == nil {
			return fmt.Errorf("unifi_ospf_router %s still exists", rs.Primary.ID)
		} else if _, ok := err.(*ui.NotFoundError); !ok { //nolint:errorlint // the SDK returns this concrete type directly.
			return err
		}
	}
	return nil
}

func testAccOspfRouterRawClient(ctx context.Context) (*ui.ApiClient, error) {
	return testAccRawClient(ctx)
}

func testAccOspfRouterConfig(routerID string, announceDefaultRoute bool) string {
	return testAccOspfRouterInterfaceConfig(routerID, fmt.Sprintf("  announce_default_route = %t", announceDefaultRoute))
}

func testAccOspfRouterInterfaceConfig(routerID, more string) string {
	return fmt.Sprintf(`
resource "unifi_network" "ospf" {
  name   = "tf-acc-ospf-net"
  subnet = "192.168.77.1/24"
  vlan   = 77
}

resource "unifi_ospf_router" "test" {
  router_id = %[1]q
%[2]s

  areas = [{
    area_id     = "0.0.0.0"
    name        = "backbone"
    area_type   = "normal"
    network_ids = [unifi_network.ospf.id]
  }]
}
`, routerID, more)
}

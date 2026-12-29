package unifi

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
)

// Each step ends with the framework's own check that the plan is empty.
func TestAccQosRule_basic(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-qos")
	const resourceName = "unifi_qos_rule.test"
	base := testAccQosRuleConfig(name, `
  objective           = "LIMIT"
  download_limit_kbps = 10000
  source              = { matching_target = "ANY" }
  destination         = { matching_target = "ANY" }`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccQosRuleCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "index"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckNoResourceAttr(resourceName, "schedule"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: testAccQosRuleConfig(name+"-2", `
  enabled               = false
  objective             = "LIMIT_AND_PRIORITIZE"
  wan_or_vpn_network_id = unifi_vpn_client.test.id
  download_limit_kbps   = 20000
  download_burst        = "SHORT"
  upload_limit_kbps     = 5000
  upload_burst          = "LONG"
  source = {
    matching_target = "NETWORK"
    network_ids     = [unifi_network.test.id]
  }
  destination = {
    matching_target = "IP"
    ips             = ["203.0.113.10", "198.51.100.0/24"]
    port            = "80,443"
  }
  schedule = {
    mode             = "EVERY_WEEK"
    repeat_on_days   = ["mon", "fri"]
    time_range_start = "09:00"
    time_range_end   = "17:00"
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "upload_limit_kbps", "5000"),
					resource.TestCheckResourceAttr(resourceName, "schedule.mode", "EVERY_WEEK"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			testAccQosRuleScheduleStep(name, `mode = "CUSTOM"
    date_start     = "2030-01-01"
    date_end       = "2030-02-01"
    repeat_on_days = ["mon"]
    time_all_day   = true`),
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			testAccQosRuleScheduleStep(name, `mode = "ONE_TIME_ONLY"
    date             = "2030-01-01"
    time_range_start = "09:00"
    time_range_end   = "17:00"`),
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			testAccQosRuleScheduleStep(name, `mode = "EVERY_DAY"
    time_range_start = "09:00"
    time_range_end   = "17:00"`),
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: testAccQosRuleConfig(name, `
  objective = "PRIORITIZE"
  source = {
    matching_target = "CLIENT"
    client_macs     = ["00:00:5e:00:53:01"]
  }
  destination = {
    matching_target = "IP"
    ip_group_id     = unifi_firewall_group.addresses.id
    port_group_id   = unifi_firewall_group.ports.id
  }`),
			},
			{
				Config: testAccQosRuleConfig(name, `
  objective         = "LIMIT"
  upload_limit_kbps = 1000
  source            = { matching_target = "ANY" }
  destination = {
    matching_target = "REGION"
    regions         = ["NZ"]
  }`),
			},
			{
				Config: testAccQosRuleConfig(name, `
  objective         = "LIMIT"
  upload_limit_kbps = 1000
  source            = { matching_target = "ANY" }
  destination = {
    matching_target = "WEB"
    web_domains     = ["example.com"]
  }`),
			},
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "upload_limit_kbps"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.web_domains"),
				),
			},
		},
	})
}

func testAccQosRuleScheduleStep(name, schedule string) resource.TestStep {
	return resource.TestStep{Config: testAccQosRuleConfig(name, `
  objective           = "LIMIT"
  download_limit_kbps = 10000
  source              = { matching_target = "ANY" }
  destination         = { matching_target = "ANY" }
  schedule = {
    `+schedule+`
  }`)}
}

func testAccQosRuleConfig(name, body string) string {
	return fmt.Sprintf(`
resource "unifi_network" "test" {
  name   = "tfacc-qos-net"
  subnet = "10.231.20.1/24"
  vlan   = 340
}

resource "unifi_vpn_client" "test" {
  name          = "tfacc-qos-vpn"
  enabled       = false
  subnet        = "10.231.21.2/24"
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
}

resource "unifi_firewall_group" "addresses" {
  name    = "tfacc-qos-addresses"
  type    = "address-group"
  members = ["203.0.113.20"]
}

resource "unifi_firewall_group" "ports" {
  name    = "tfacc-qos-ports"
  type    = "port-group"
  members = ["443"]
}

resource "unifi_qos_rule" "test" {
  name = %q
%s
}
`, name, body)
}

func testAccQosRuleCheckDestroy(state *terraform.State) error {
	return testAccRulesGone(state, "unifi_qos_rule", func(ctx context.Context, c *ui.ApiClient, site, id string) error {
		_, err := c.GetQOSRule(ctx, site, id)
		return err
	})
}

// testAccRulesGone fails while get still finds a destroyed object.
func testAccRulesGone(
	state *terraform.State, typeName string, get func(ctx context.Context, c *ui.ApiClient, site, id string) error,
) error {
	ctx := context.Background()
	client, err := testAccRawClient(ctx)
	if err != nil {
		return err
	}
	for _, rs := range state.RootModule().Resources {
		if rs.Type != typeName {
			continue
		}
		err := get(ctx, client, rs.Primary.Attributes["site"], rs.Primary.ID)
		if err == nil {
			return fmt.Errorf("%s %s still exists", typeName, rs.Primary.ID)
		}
		if _, ok := errors.AsType[*ui.NotFoundError](err); !ok {
			return err
		}
	}
	return nil
}

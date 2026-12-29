package unifi

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
)

// Each step ends with the framework's own check that the plan is empty.
func TestAccAclRule_basic(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-acl")
	const resourceName = "unifi_acl_rule.test"
	base := testAccAclRuleConfig(name, `
  type   = "IPV4"
  action = "BLOCK"
  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.test.id]
  }
  destination = {
    type = "IP_OR_SUBNET"
    ips  = ["192.0.2.0/24"]
  }`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccAclRuleCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "rule_index"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckNoResourceAttr(resourceName, "protocol"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: testAccAclRuleConfig(name+"-2", `
  type        = "IPV4"
  action      = "ALLOW"
  enabled     = false
  description = "Cameras only answer the recorder"
  rule_index  = 5
  protocol    = "TCP"
  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.test.id]
    ports       = [1024]
  }
  destination = {
    type  = "IP_OR_SUBNET"
    ips   = ["192.0.2.0/24", "198.51.100.10"]
    ports = [80, 443]
  }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "rule_index", "5"),
					resource.TestCheckResourceAttr(resourceName, "destination.ports.#", "2"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: testAccAclRuleConfig(name, `
  type       = "MAC"
  action     = "BLOCK"
  network_id = unifi_network.test.id
  source = {
    type        = "CLIENT_MAC"
    client_macs = ["00:00:5e:00:53:01"]
    mac_mask    = "ff:ff:ff:00:00:00"
  }
  destination = {
    type        = "CLIENT_MAC"
    client_macs = ["00:00:5e:00:53:02"]
  }`),
			},
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "description"),
					resource.TestCheckNoResourceAttr(resourceName, "network_id"),
					resource.TestCheckNoResourceAttr(resourceName, "source.ports"),
				),
			},
		},
	})
}

// An empty list matches any network, on create too.
func TestAccAclRule_matchesAnything(t *testing.T) {
	const resourceName = "unifi_acl_rule.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccAclRuleCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccAclRuleConfig(acctest.RandomWithPrefix("tf-acc-acl"), `
  type   = "IPV4"
  action = "BLOCK"
  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.test.id]
  }
  destination = {
    type        = "NETWORK"
    network_ids = []
  }`),
				Check: resource.TestCheckResourceAttr(resourceName, "destination.network_ids.#", "0"),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
		},
	})
}

func testAccAclRuleCheckDestroy(state *terraform.State) error {
	return testAccRulesGone(state, "unifi_acl_rule", func(ctx context.Context, c *ui.ApiClient, site, id string) error {
		_, err := c.GetACLRule(ctx, site, id)
		return err
	})
}

func testAccAclRuleConfig(name, body string) string {
	return fmt.Sprintf(`
resource "unifi_network" "test" {
  name   = "tfacc-acl-net"
  subnet = "10.231.22.1/24"
  vlan   = 342
}

resource "unifi_acl_rule" "test" {
  name = %q
%s
}
`, name, body)
}

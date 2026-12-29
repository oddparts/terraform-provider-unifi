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
func TestAccWanSla_basic(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-sla")
	const resourceName = "unifi_wan_sla.test"
	base := testAccWanSlaConfig(name, `
  monitor_health_type = "ALL"
  monitors = [{
    type        = "ICMP"
    target      = "192.0.2.1"
    interval    = 10
    time_period = 60
    alert       = { threshold_policy = "any", loss_threshold = 5 }
  }]`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(state *terraform.State) error {
			return testAccRulesGone(state, "unifi_wan_sla", func(ctx context.Context, c *ui.ApiClient, site, id string) error {
				_, err := c.GetWANSLA(ctx, site, id)
				return err
			})
		},
		Steps: []resource.TestStep{
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "monitors.#", "1"),
					resource.TestCheckNoResourceAttr(resourceName, "monitor_down_threshold"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: testAccWanSlaConfig(name+"-2", `
  monitor_health_type    = "CUSTOM"
  monitor_down_threshold = 2
  monitors = [
    {
      type        = "DNS"
      target      = "198.51.100.53"
      domain      = "example.com"
      interval    = 30
      time_period = 120
      alert       = { threshold_policy = "loss-plus-one", latency_threshold = 200, loss_threshold = 20 }
    },
    {
      type        = "ICMP"
      target      = "192.0.2.1"
      interval    = 5
      time_period = 30
      alert = {
        threshold_policy  = "any-two"
        latency_threshold = 100
        jitter_threshold  = 30
        loss_threshold    = 10
      }
    },
  ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "monitor_down_threshold", "2"),
					resource.TestCheckResourceAttr(resourceName, "monitors.0.domain", "example.com"),
				),
			},
			{ResourceName: resourceName, ImportState: true, ImportStateVerify: true},
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "monitor_down_threshold"),
					resource.TestCheckNoResourceAttr(resourceName, "monitors.0.domain"),
					resource.TestCheckNoResourceAttr(resourceName, "monitors.0.alert.latency_threshold"),
				),
			},
		},
	})
}

func testAccWanSlaConfig(name, body string) string {
	return fmt.Sprintf(`
resource "unifi_wan_sla" "test" {
  name = %q
%s
}
`, name, body)
}

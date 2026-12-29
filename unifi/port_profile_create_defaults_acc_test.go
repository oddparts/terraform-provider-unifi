package unifi

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// A profile created with only a name must store what the schema's defaults
// have always sent, attribute by attribute: making those defaults create-only
// may not change what a new profile gets. Each value below is the default the
// schema carried before the change.
func TestAccPortProfileFramework_createStoresTheDefaults(t *testing.T) {
	site := testAccDeviceSite()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "unifi_port_profile" "fresh" {
  name = "tfacc-create-defaults"
}
`,
			Check: func(state *terraform.State) error {
				id := state.RootModule().Resources["unifi_port_profile.fresh"].Primary.ID
				stored, err := testAccRawDeviceClient(t).GetPortProfile(context.Background(), site, id)
				if err != nil {
					return err
				}
				for attribute, held := range map[string]bool{
					"autoneg":                        stored.Autoneg != nil && *stored.Autoneg,
					"dot1x_ctrl":                     util.OrZero(stored.Dot1XCtrl) == "force_authorized",
					"egress_rate_limit_kbps_enabled": !util.OrZero(stored.EgressRateLimitKbpsEnabled),
					"full_duplex":                    !util.OrZero(stored.FullDuplex),
					"isolation":                      !util.OrZero(stored.Isolation),
					"lldpmed_enabled":                util.OrZero(stored.LldpmedEnabled),
					"op_mode":                        util.OrZero(stored.OpMode) == "switch",
					"port_keepalive_enabled":         !util.OrZero(stored.PortKeepaliveEnabled),
					"port_security_enabled":          !util.OrZero(stored.PortSecurityEnabled),
					"stormctrl_bcast_enabled":        !util.OrZero(stored.StormctrlBroadcastastEnabled),
					"stormctrl_mcast_enabled":        !util.OrZero(stored.StormctrlMcastEnabled),
					"stormctrl_ucast_enabled":        !util.OrZero(stored.StormctrlUcastEnabled),
				} {
					if !held {
						return fmt.Errorf("a new profile stored a non-default %s: %+v", attribute, stored)
					}
				}
				return nil
			},
		}},
	})
}

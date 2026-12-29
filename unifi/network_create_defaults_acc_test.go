package unifi

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// A network created from a minimal configuration must store what the
// schema's defaults have always sent, attribute by attribute: making those
// defaults create-only may not change what a new network gets.
func TestAccNetworkFramework_createStoresTheDefaults(t *testing.T) {
	site := testAccDeviceSite()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "unifi_network" "fresh" {
  name   = "tfacc-create-defaults"
  subnet = "10.98.0.1/24"
  vlan   = 98
}
`,
			Check: func(state *terraform.State) error {
				id := state.RootModule().Resources["unifi_network.fresh"].Primary.ID
				stored, err := testAccRawDeviceClient(t).GetNetwork(context.Background(), site, id)
				if err != nil {
					return err
				}
				for attribute, held := range map[string]bool{
					"auto_scale":                      util.OrZero(stored.AutoScaleEnabled),
					"dhcp_guarding.enabled":           !util.OrZero(stored.DHCPguardEnabled),
					"dhcp_server.enabled":             util.OrZero(stored.DHCPDEnabled),
					"dhcp_server.boot.enabled":        !util.OrZero(stored.DHCPDBootEnabled),
					"dhcp_server.conflict_checking":   util.OrZero(stored.DHCPDConflictChecking),
					"dhcp_server.dns_enabled":         !util.OrZero(stored.DHCPDDNSEnabled),
					"dhcp_server.gateway_enabled":     !util.OrZero(stored.DHCPDGatewayEnabled),
					"dhcp_server.ntp_enabled":         !util.OrZero(stored.DHCPDNtpEnabled),
					"dhcp_server.time_offset_enabled": !util.OrZero(stored.DHCPDTimeOffsetEnabled),
					"dhcp_server.wins.enabled":        !util.OrZero(stored.DHCPDWinsEnabled),
					"dhcp_v6_server.enabled":          !util.OrZero(stored.DHCPDV6Enabled),
					"enabled":                         stored.Enabled,
					"igmp_snooping":                   !util.OrZero(stored.IGMPSnooping),
					"internet_access":                 stored.InternetAccessEnabled == nil || *stored.InternetAccessEnabled,
					"network_isolation":               !util.OrZero(stored.NetworkIsolationEnabled),
				} {
					if !held {
						return fmt.Errorf("a new network stored a non-default %s: %+v", attribute, stored)
					}
				}
				return nil
			},
		}},
	})
}

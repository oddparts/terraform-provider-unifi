package unifi

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// Adopting a network must plan nothing and leave the controller as it was.
// The network is created outside Terraform with a value away from the
// create-time default on every swept attribute the controller will hold,
// then imported with a configuration that names only the network and the
// plain optional subnet and vlan, which a configuration owns outright.
//
// dhcp_v6_server.enabled is not covered: the controller drops it on a network
// with no IPv6 configured.
func TestAccNetworkFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	created, err := client.CreateNetwork(context.Background(), site, &unifi.Network{
		Name:         util.Ptr("tfacc-adopt-network"),
		Purpose:      unifi.PurposeCorporate,
		NetworkGroup: util.Ptr("LAN"),
		IPSubnet:     util.Ptr("10.99.0.1/24"),
		VLAN:         util.Ptr(int64(99)),
		VLANEnabled:  true,
		// The controller refuses the enabled DHCP options below without their
		// addresses (api.err.MissingIPAddress).
		DHCPDStart:      util.Ptr("10.99.0.100"),
		DHCPDStop:       util.Ptr("10.99.0.200"),
		DHCPDGateway:    util.Ptr("10.99.0.1"),
		DHCPDDNS1:       util.Ptr("10.99.0.1"),
		DHCPDNtp1:       util.Ptr("10.99.0.1"),
		DHCPDWins1:      util.Ptr("10.99.0.1"),
		DHCPDIP1:        "10.99.0.1",
		DHCPDBootServer: "10.99.0.1",
		// Each of these is the opposite of the schema's create-time default.
		AutoScaleEnabled:        false,
		DHCPguardEnabled:        true,
		DHCPDEnabled:            false,
		DHCPDBootEnabled:        true,
		DHCPDConflictChecking:   false,
		DHCPDDNSEnabled:         true,
		DHCPDGatewayEnabled:     true,
		DHCPDNtpEnabled:         true,
		DHCPDTimeOffsetEnabled:  true,
		DHCPDWinsEnabled:        true,
		Enabled:                 false,
		IGMPSnooping:            true,
		InternetAccessEnabled:   false,
		NetworkIsolationEnabled: true,
	})
	if err != nil {
		t.Fatalf("creating the network outside Terraform: %v", err)
	}
	t.Cleanup(func() { _ = client.DeleteNetwork(context.Background(), site, created.ID, "tfacc-adopt-network") })
	before, err := client.GetNetwork(context.Background(), site, created.ID)
	if err != nil {
		t.Fatalf("reading the network back: %v", err)
	}
	// A value the controller replaced with the default would make the no-op
	// plan below trivially true for that attribute, so each must have held.
	for attribute, held := range map[string]bool{
		"auto_scale":                      !before.AutoScaleEnabled,
		"dhcp_guarding.enabled":           before.DHCPguardEnabled,
		"dhcp_server.enabled":             !before.DHCPDEnabled,
		"dhcp_server.boot.enabled":        before.DHCPDBootEnabled,
		"dhcp_server.conflict_checking":   !before.DHCPDConflictChecking,
		"dhcp_server.dns_enabled":         before.DHCPDDNSEnabled,
		"dhcp_server.gateway_enabled":     before.DHCPDGatewayEnabled,
		"dhcp_server.ntp_enabled":         before.DHCPDNtpEnabled,
		"dhcp_server.time_offset_enabled": before.DHCPDTimeOffsetEnabled,
		"dhcp_server.wins.enabled":        before.DHCPDWinsEnabled,
		"enabled":                         !before.Enabled,
		"igmp_snooping":                   before.IGMPSnooping,
		"internet_access":                 !before.InternetAccessEnabled,
		"network_isolation":               before.NetworkIsolationEnabled,
	} {
		if !held {
			t.Errorf("the controller did not keep the non-default %s; the test cannot cover it", attribute)
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = unifi_network.adopted
  id = %q
}

resource "unifi_network" "adopted" {
  name   = "tfacc-adopt-network"
  subnet = "10.99.0.1/24"
  vlan   = 99
}
`, created.ID),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_network.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				after, err := client.GetNetwork(context.Background(), site, created.ID)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after) {
					return fmt.Errorf("adopting the network changed it on the controller:\nbefore %+v\nafter  %+v", before, after)
				}
				return nil
			},
		}},
	})
}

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

// Adopting a port profile must plan nothing and leave the controller as it
// was. The profile is created outside Terraform with a value away from the
// schema's create-time default on every attribute that has one, and with no
// dot1x_idle_timeout at all, then imported with a configuration that names
// only the profile. A schema Default on any of those attributes plans the
// default back and the apply writes it; a create-only default keeps what the
// controller holds.
//
// op_mode stays "switch": 10.6.101 accepts no other value.
func TestAccPortProfileFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	created, err := client.CreatePortProfile(context.Background(), site, &unifi.PortProfile{
		Name:                         new("tfacc-adopt-profile"),
		Autoneg:                      new(false), // default true
		Dot1XCtrl:                    new("auto"),
		EgressRateLimitKbpsEnabled:   new(true),
		FullDuplex:                   new(true),
		Isolation:                    new(true),
		LldpmedEnabled:               new(false), // default true
		OpMode:                       new("switch"),
		PortKeepaliveEnabled:         new(true),
		PortSecurityEnabled:          new(true),
		StormctrlBroadcastastEnabled: new(true),
		StormctrlMcastEnabled:        new(true),
		StormctrlUcastEnabled:        new(true),
	})
	if err != nil {
		t.Fatalf("creating the profile outside Terraform: %v", err)
	}
	// Deleting twice is harmless: if the test imports the profile, its destroy
	// gets there first and this answers not found.
	t.Cleanup(func() { _ = client.DeletePortProfile(context.Background(), site, created.ID) })
	if created.Dot1XIDleTimeout != nil {
		t.Fatalf("the controller stored dot1x_idle_timeout=%d unasked; this test needs a "+
			"profile without it", *created.Dot1XIDleTimeout)
	}
	before, err := client.GetPortProfile(context.Background(), site, created.ID)
	if err != nil {
		t.Fatalf("reading the profile back: %v", err)
	}
	// A controller that ignored these and stored the defaults would make the
	// no-op plan below trivially true.
	stored := map[string]bool{
		"autoneg": before.Autoneg != nil && !*before.Autoneg, "dot1x_ctrl": util.OrZero(before.Dot1XCtrl) == "auto",
		"egress_rate_limit_kbps_enabled": util.OrZero(before.EgressRateLimitKbpsEnabled),
		"full_duplex":                    util.OrZero(before.FullDuplex), "isolation": util.OrZero(before.Isolation),
		"lldpmed_enabled": !util.OrZero(before.LldpmedEnabled), "port_keepalive_enabled": util.OrZero(before.PortKeepaliveEnabled),
		"port_security_enabled": util.OrZero(before.PortSecurityEnabled), "stormctrl_bcast_enabled": util.OrZero(before.StormctrlBroadcastastEnabled),
		"stormctrl_mcast_enabled": util.OrZero(before.StormctrlMcastEnabled), "stormctrl_ucast_enabled": util.OrZero(before.StormctrlUcastEnabled),
	}
	for attribute, held := range stored {
		if !held {
			t.Errorf("the controller did not keep the non-default %s; the test cannot cover it", attribute)
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = unifi_port_profile.adopted
  id = %q
}

resource "unifi_port_profile" "adopted" {
  name = "tfacc-adopt-profile"
}
`, created.ID),
			// An import block applies whatever its plan carries, so a clean plan
			// after the apply proves nothing: a default would already be
			// written. The import plan itself must change nothing.
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_port_profile.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				after, err := client.GetPortProfile(context.Background(), site, created.ID)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after) {
					return fmt.Errorf("adopting the profile changed it on the controller:\nbefore %+v\nafter  %+v", before, after)
				}
				return nil
			},
		}},
	})
}

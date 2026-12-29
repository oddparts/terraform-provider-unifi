package unifi

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"oddparts.dev/go-unifi/unifi"
)

// A Network 10.6 port profile can carry no autoneg key at all. Adopting one
// with a configuration that leaves autoneg out must plan nothing, record
// autoneg as null rather than false, and leave the controller as it was. A
// false in state would be written into generated configuration, and the
// Network 11 migration's "autoneg": true would then plan autonegotiation off.
// On Network 11 the same create stores autoneg, and adoption must keep it.
func TestAccPortProfileFramework_adoptWithoutAutoneg(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	created, err := client.CreatePortProfile(context.Background(), site, &unifi.PortProfile{
		Name:   new("tfacc-adopt-no-autoneg"),
		OpMode: new("switch"),
	})
	if err != nil {
		t.Fatalf("creating the profile outside Terraform: %v", err)
	}
	// Deleting twice is harmless: the test's destroy usually gets there first.
	t.Cleanup(func() { _ = client.DeletePortProfile(context.Background(), site, created.ID) })
	before, err := client.GetPortProfile(context.Background(), site, created.ID)
	if err != nil {
		t.Fatalf("reading the profile back: %v", err)
	}
	// 10.6 stores the profile without the key. 11 fills in autoneg itself,
	// which is the migrated profile the next plan meets: adopting that must
	// plan nothing too, and record the stored value.
	var wantAutoneg knownvalue.Check = knownvalue.Null()
	if before.Autoneg != nil {
		if client.Version() == unifi.FloorVersion {
			t.Fatalf("Network %s stored autoneg=%t on a create that omitted it; this test needs "+
				"a profile without the key", unifi.FloorVersion, *before.Autoneg)
		}
		t.Logf("Network %s stored autoneg=%t on a create that omitted it", client.Version(), *before.Autoneg)
		wantAutoneg = knownvalue.Bool(*before.Autoneg)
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
  name = "tfacc-adopt-no-autoneg"
}
`, created.ID),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_port_profile.adopted", plancheck.ResourceActionNoop),
				},
			},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue("unifi_port_profile.adopted",
					tfjsonpath.New("autoneg"), wantAutoneg),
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

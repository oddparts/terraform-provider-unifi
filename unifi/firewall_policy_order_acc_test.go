package unifi

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// TestAccFirewallPolicyOrder orders three policies between built-in zones,
// around one made outside Terraform. Every step ends with the framework's
// empty-plan check, which also covers the policies' own index.
func TestAccFirewallPolicyOrder(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	ctx := context.Background()
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	zones := zonesByKey(t, client, site)
	source, destination := zones["internal"], zones["external"]
	if source == "" || destination == "" {
		t.Fatalf("missing built-in zones: %v", zones)
	}
	const address = "unifi_firewall_policy_order.test"
	policies := ""
	for _, name := range []string{"a", "b", "c"} {
		policies += fmt.Sprintf(`
resource "unifi_firewall_policy" %[1]q {
  name        = "tfacc-order-%[1]s"
  action      = "BLOCK"
  source      = { zone_id = %[2]q, matching_target = "ANY" }
  destination = { zone_id = %[3]q, matching_target = "ANY" }
}
`, name, source, destination)
	}
	ids := func(names ...string) string {
		for i, name := range names {
			names[i] = "unifi_firewall_policy." + name + ".id"
		}
		return "[" + strings.Join(names, ", ") + "]"
	}
	config := func(lists string) string {
		return policies + fmt.Sprintf(`
resource "unifi_firewall_policy_order" "test" {
  source_zone_id      = %q
  destination_zone_id = %q
  %s
}
`, source, destination, lists)
	}
	order := func() *ui.FirewallPolicyOrder {
		listed, err := client.ListFirewallPolicy(ctx, site)
		if err != nil {
			t.Fatalf("list the policies: %v", err)
		}
		return firewallPolicyOrderOf(listed, source, destination)
	}
	// stored compares the names on the controller, "|" being the predefined ones.
	stored := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			listed, err := client.ListFirewallPolicy(ctx, site)
			if err != nil {
				return err
			}
			names := map[string]string{"|": "tfacc-order-|"}
			for _, policy := range listed {
				names[policy.ID] = util.OrZero(policy.Name)
			}
			now := order()
			var got []string
			for _, id := range append(append(now.BeforePredefinedIDs, "|"), now.AfterPredefinedIDs...) {
				if name, ours := strings.CutPrefix(names[id], "tfacc-order-"); ours {
					got = append(got, name)
				}
			}
			if strings.Join(got, " ") != want {
				var pair strings.Builder
				for _, p := range listed {
					if from, to := firewallPolicyZones(&p); from == source && to == destination {
						fmt.Fprintf(&pair, "\n%s %q index %d predefined %t",
							p.ID, util.OrZero(p.Name), util.OrZero(p.Index), util.OrZero(p.Predefined))
					}
				}
				return fmt.Errorf("the order is %q, want %q, of%s", strings.Join(got, " "), want, &pair)
			}
			return nil
		}
	}
	update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
	}}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("before_predefined_ids = " + ids("c", "a", "b")),
				Check:  stored("c a b |"),
			},
			{
				ResourceName: address, ImportState: true, ImportStateVerify: true,
				ImportStateId: source + ":" + destination,
				// Other policies between the two zones would be imported as well.
				ImportStateVerifyIgnore: []string{"before_predefined_ids", "after_predefined_ids"},
			},
			{
				// An unlisted policy, then an order changed in the UI.
				PreConfig: func() {
					unlisted, err := client.CreateFirewallPolicy(ctx, site, &ui.FirewallPolicy{
						Name: new("tfacc-order-ui"), Action: new("BLOCK"), Enabled: new(true),
						Protocol: new("all"), Version: new("BOTH"), ConnectionStateType: new("ALL"),
						ConnectionStates: []string{},
						Schedule:         &ui.FirewallPolicySchedule{Mode: new("ALWAYS")},
						Source:           &ui.FirewallPolicySource{ZoneID: new(source), MatchingTarget: new("ANY"), PortMatchingType: new("ANY")},
						Destination:      &ui.FirewallPolicyDestination{ZoneID: new(destination), MatchingTarget: new("ANY"), PortMatchingType: new("ANY")},
					})
					if err != nil {
						t.Fatalf("create the unlisted policy: %v", err)
					}
					t.Cleanup(func() {
						if err := client.DeleteFirewallPolicy(ctx, site, unlisted.ID); err != nil {
							t.Errorf("delete the unlisted policy: %v", err)
						}
					})
					now := order()
					last := len(now.BeforePredefinedIDs) - 1
					now.BeforePredefinedIDs[last], now.BeforePredefinedIDs[last-1] =
						now.BeforePredefinedIDs[last-1], now.BeforePredefinedIDs[last]
					now.BeforePredefinedIDs[last-2], now.BeforePredefinedIDs[last-3] =
						now.BeforePredefinedIDs[last-3], now.BeforePredefinedIDs[last-2]
					if _, err := client.ReorderFirewallPolicies(ctx, site, now); err != nil {
						t.Fatalf("reorder outside Terraform: %v", err)
					}
				},
				Config:           config("before_predefined_ids = " + ids("c", "a", "b")),
				ConfigPlanChecks: update,
				Check:            stored("c a ui b |"),
			},
			{
				Config:           config("before_predefined_ids = " + ids("b", "c") + "\n  after_predefined_ids = " + ids("a")),
				ConfigPlanChecks: update,
				Check:            stored("b c ui | a"),
			},
			{
				Config:           config("after_predefined_ids = " + ids("a", "c")),
				ConfigPlanChecks: update,
				Check:            stored("b ui | a c"),
			},
			{
				// Destroying the order leaves the policies where they are.
				Config: policies,
				Check:  stored("b ui | a c"),
			},
		},
	})
}

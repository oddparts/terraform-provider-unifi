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

// zonesByKey maps each built-in zone's zone_key to its id.
func zonesByKey(t *testing.T, client *unifi.ApiClient, site string) map[string]string {
	t.Helper()
	zones, err := client.ListFirewallZone(context.Background(), site)
	if err != nil {
		t.Fatalf("listing zones: %v", err)
	}
	keys := map[string]string{}
	for _, zone := range zones {
		if util.OrZero(zone.ZoneKey) != "" {
			keys[util.OrZero(zone.ZoneKey)] = zone.ID
		}
	}
	return keys
}

// Adopting a firewall policy must plan nothing and leave the controller as it
// was. Network 11's re-key cannot re-home policies, so ubitofu re-imports them
// with state rm plus import; this is that import. The policy is created
// outside Terraform with every swept attribute away from its create-time
// default, then imported with a configuration that states only what a policy
// configuration must. create_allow_respond is not covered: the controller
// refuses it between the internal and external zones
// (api.err.FirewallPolicyCreateRespondTrafficPolicyNotAllowed).
func TestAccFirewallPolicyFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	ctx := context.Background()
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	zones := zonesByKey(t, client, site)
	internal, external := zones["internal"], zones["external"]
	if internal == "" || external == "" {
		t.Fatalf("missing built-in zones: %v", zones)
	}
	addresses, err := client.CreateFirewallGroup(ctx, site, &unifi.FirewallGroup{
		Name: new("tfacc-adopt-addresses"), GroupType: new("address-group"), GroupMembers: []string{"192.0.2.10"},
	})
	if err != nil {
		t.Fatalf("creating the address group: %v", err)
	}
	t.Cleanup(func() { _ = client.DeleteFirewallGroup(ctx, site, addresses.ID) })
	ports, err := client.CreateFirewallGroup(ctx, site, &unifi.FirewallGroup{
		Name: new("tfacc-adopt-ports"), GroupType: new("port-group"), GroupMembers: []string{"443"},
	})
	if err != nil {
		t.Fatalf("creating the port group: %v", err)
	}
	t.Cleanup(func() { _ = client.DeleteFirewallGroup(ctx, site, ports.ID) })

	created, err := client.CreateFirewallPolicy(ctx, site, &unifi.FirewallPolicy{
		Name:   new("tfacc-adopt-policy"),
		Action: new("ALLOW"),
		// The controller fails on a null connection_states.
		ConnectionStateType: new("ALL"),
		ConnectionStates:    []string{},
		// and on a null schedule.
		Schedule: &unifi.FirewallPolicySchedule{Mode: new("ALWAYS")},
		// Each of these is away from the schema's create-time default.
		Description: new("adopted"),
		Enabled:     new(false),
		Logging:     new(true),
		Version:     new("BOTH"),
		Protocol:    new("tcp"),
		Source: &unifi.FirewallPolicySource{
			ZoneID: new(internal), MatchingTarget: new("IP"), MatchingTargetType: new("OBJECT"),
			IPGroupID: new(addresses.ID), PortMatchingType: new("OBJECT"), PortGroupID: new(ports.ID),
		},
		Destination: &unifi.FirewallPolicyDestination{
			ZoneID: new(external), MatchingTarget: new("IP"), MatchingTargetType: new("OBJECT"),
			IPGroupID: new(addresses.ID), PortMatchingType: new("OBJECT"), PortGroupID: new(ports.ID),
		},
	})
	if err != nil {
		t.Fatalf("creating the policy outside Terraform: %v", err)
	}
	t.Cleanup(func() { _ = client.DeleteFirewallPolicy(ctx, site, created.ID) })
	before, err := client.GetFirewallPolicy(ctx, site, created.ID)
	if err != nil {
		t.Fatalf("reading the policy back: %v", err)
	}
	held := map[string]bool{
		"description": util.OrZero(before.Description) == "adopted",
		"enabled":     !util.OrZero(before.Enabled),
		"ip_version":  util.OrZero(before.Version) == "BOTH",
		"logging":     util.OrZero(before.Logging),
		"protocol":    util.OrZero(before.Protocol) == "tcp",
	}
	if before.Source != nil {
		held["source.ip_group_id"] = util.OrZero(before.Source.IPGroupID) == addresses.ID
		held["source.port_group_id"] = util.OrZero(before.Source.PortGroupID) == ports.ID
		held["source.port_matching_type"] = util.OrZero(before.Source.PortMatchingType) == "OBJECT"
	}
	if before.Destination != nil {
		held["destination.ip_group_id"] = util.OrZero(before.Destination.IPGroupID) == addresses.ID
		held["destination.port_group_id"] = util.OrZero(before.Destination.PortGroupID) == ports.ID
		held["destination.port_matching_type"] = util.OrZero(before.Destination.PortMatchingType) == "OBJECT"
	}
	if len(held) != 11 {
		t.Errorf("the controller returned no source or destination: %+v", before)
	}
	for attribute, kept := range held {
		if !kept {
			t.Errorf("the controller did not keep the non-default %s; the test cannot cover it", attribute)
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = unifi_firewall_policy.adopted
  id = %q
}

resource "unifi_firewall_policy" "adopted" {
  name   = "tfacc-adopt-policy"
  action = "ALLOW"
  source = {
    zone_id              = %q
    matching_target      = "IP"
  }
  destination = {
    zone_id              = %q
    matching_target      = "IP"
  }
}
`, created.ID, internal, external),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_firewall_policy.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				after, err := client.GetFirewallPolicy(ctx, site, created.ID)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after) {
					return fmt.Errorf("adopting the policy changed it on the controller:\nbefore %+v\nafter  %+v", before, after)
				}
				return nil
			},
		}},
	})
}

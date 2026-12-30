package unifi

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// TestAccFirewallPolicyFramework_matches moves one policy through the matches
// a source and a destination can hold. Every step ends with the framework's
// empty-plan check, and the last ones read the controller to see that a match
// taken out of the configuration is gone from it.
func TestAccFirewallPolicyFramework_matches(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	zones := zonesByKey(t, client, site)
	internal, external := zones["internal"], zones["external"]
	if internal == "" || external == "" {
		t.Fatalf("missing built-in zones: %v", zones)
	}
	const address = "unifi_firewall_policy.test"
	config := func(source, destination string) string {
		return fmt.Sprintf(`
resource "unifi_firewall_group" "domains" {
  name    = "tfacc-match-domains"
  type    = "domain-group"
  members = ["example.com"]
}

resource "unifi_firewall_policy" "test" {
  name   = "tfacc-match"
  action = "BLOCK"
  source = {
    zone_id = %q
    %s
  }
  destination = {
    zone_id = %q
    %s
  }
}
`, internal, source, external, destination)
	}
	stored := func(state *terraform.State) error {
		policy, err := client.GetFirewallPolicy(context.Background(), site, state.RootModule().Resources[address].Primary.ID)
		if err != nil {
			return err
		}
		if s := policy.Source; len(s.MACs)+len(s.ClientMACs) > 0 {
			return fmt.Errorf("the source still matches %v %v", s.MACs, s.ClientMACs)
		}
		if d := policy.Destination; len(d.Regions)+len(d.WebDomains) > 0 || util.OrZero(d.WebGroupID) != "" {
			return fmt.Errorf("the destination still matches %v %v %q", d.Regions, d.WebDomains, util.OrZero(d.WebGroupID))
		}
		return nil
	}
	const anyTarget = `matching_target = "ANY"`
	attr := resource.TestCheckResourceAttr
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("matching_target = \"MAC\"\nmacs = [\"00:00:5e:00:53:01\"]", anyTarget),
				Check: resource.ComposeTestCheckFunc(
					attr(address, "source.macs.#", "1"), attr(address, "source.macs.0", "00:00:5e:00:53:01")),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				Config: config("matching_target = \"MAC\"\nmacs = [\"00:00:5e:00:53:01\", \"00:00:5e:00:53:02\"]", anyTarget),
				Check:  attr(address, "source.macs.#", "2"),
			},
			{
				Config: config("matching_target = \"CLIENT\"\nclient_macs = [\"00:00:5e:00:53:01\"]", anyTarget),
				Check: resource.ComposeTestCheckFunc(
					attr(address, "source.client_macs.#", "1"), attr(address, "source.macs.#", "0")),
			},
			{
				Config: config(anyTarget, "matching_target = \"REGION\"\nregions = [\"US\"]"),
				Check:  attr(address, "destination.regions.0", "US"),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				Config: config(anyTarget, "matching_target = \"REGION\"\nregions = [\"NZ\", \"US\"]"),
				Check:  attr(address, "destination.regions.#", "2"),
			},
			{
				Config: config(anyTarget, "matching_target = \"WEB\"\nweb_group_id = unifi_firewall_group.domains.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(address, "destination.web_group_id", "unifi_firewall_group.domains", "id"),
					attr(address, "destination.matching_target_type", "OBJECT"),
					attr(address, "destination.regions.#", "0")),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				Config: config(anyTarget, "matching_target = \"WEB\"\nweb_domains = [\"example.org\"]"),
				Check: resource.ComposeTestCheckFunc(
					attr(address, "destination.web_domains.0", "example.org"),
					attr(address, "destination.matching_target_type", "SPECIFIC")),
			},
			{Config: config(anyTarget, anyTarget), Check: stored},
		},
	})
}

// A source region is traffic arriving from outside, so the policy runs from
// the external zone to the internal one.
func TestAccFirewallPolicyFramework_sourceRegion(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	zones := zonesByKey(t, client, site)
	internal, external := zones["internal"], zones["external"]
	if internal == "" || external == "" {
		t.Fatalf("missing built-in zones: %v", zones)
	}
	const address = "unifi_firewall_policy.test"
	config := func(source string) string {
		return fmt.Sprintf(`
resource "unifi_firewall_policy" "test" {
  name   = "tfacc-source-region"
  action = "BLOCK"
  source = {
    zone_id = %q
    %s
  }
  destination = {
    zone_id         = %q
    matching_target = "ANY"
  }
}
`, external, source, internal)
	}
	attr := resource.TestCheckResourceAttr
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("matching_target = \"REGION\"\nregions = [\"US\"]"),
				Check:  attr(address, "source.regions.0", "US"),
			},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				Config: config("matching_target = \"REGION\"\nregions = [\"NZ\", \"US\"]"),
				Check:  attr(address, "source.regions.#", "2"),
			},
			{
				Config: config("matching_target = \"ANY\""),
				Check: func(state *terraform.State) error {
					policy, err := client.GetFirewallPolicy(context.Background(), site, state.RootModule().Resources[address].Primary.ID)
					if err != nil {
						return err
					}
					if len(policy.Source.Regions) > 0 {
						return fmt.Errorf("the source still matches %v", policy.Source.Regions)
					}
					return nil
				},
			},
		},
	})
}

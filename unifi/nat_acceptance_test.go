package unifi

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
)

// TestAccNat_basic creates a MASQUERADE rule against a WAN interface, updates
// one attribute, and imports by id. out_interface must be a WAN networkconf
// _id (the controller answers api.err.NatRuleInvalidNetworkConf for anything
// else, and the string "wan" is not one), so the test applies a unifi_wan and
// references its id -- unifi_network cannot stand in, its purpose validator
// rejects "wan". That unifi_wan adopts the primary WAN and deletes it on
// destroy, hence testAccRestoreDefaultWAN.
//
// protocol is set explicitly: the behaviour artifact records it required on
// create, so the compiler serves it as a required attribute and a config that
// omits it does not validate.
//
// unifi_nat.test sets rule_index and unifi_nat.unindexed leaves it unset, so
// the provider chooses one. The controller counts a missing index as a value,
// and the migrated Network 11 fixture already holds an index-less rule, so a
// create sent without an index there would be refused as a duplicate.
func TestAccNat_basic(t *testing.T) {
	testAccRestoreDefaultWAN(t)
	name := acctest.RandomWithPrefix("tf-acc-nat")
	const resourceName = "unifi_nat.test"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			preCheck(t)
			testAccLogSiteNatRules(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccNatCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccNatConfig(name, "created by tfacc", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrPair(
						resourceName, "out_interface", "unifi_wan.test", "id"),
					resource.TestCheckResourceAttr(resourceName, "type", "MASQUERADE"),
					resource.TestCheckResourceAttr(resourceName, "ip_version", "IPV4"),
					resource.TestCheckResourceAttr(resourceName, "protocol", "all"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "logging", "false"),
					resource.TestCheckResourceAttr(resourceName, "description", "created by tfacc"),
					resource.TestCheckResourceAttr(resourceName, "rule_index", "4242"),
					resource.TestCheckResourceAttrSet("unifi_nat.unindexed", "rule_index"),
					testAccCheckNatRuleIndexStored("unifi_nat.unindexed"),
					resource.TestCheckResourceAttr(
						resourceName, "source_filter.filter_type", "NONE"),
					resource.TestCheckResourceAttr(
						resourceName, "destination_filter.filter_type", "NONE"),
					// The controller adds these on create; the read-back must
					// carry them.
					resource.TestCheckResourceAttr(resourceName, "exclude", "false"),
					resource.TestCheckResourceAttr(resourceName, "is_predefined", "false"),
					resource.TestCheckResourceAttr(
						resourceName, "pppoe_use_base_interface", "false"),
				),
			},
			{
				Config: testAccNatConfig(name, "updated by tfacc", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						resourceName, "description", "updated by tfacc"),
					resource.TestCheckResourceAttr(resourceName, "logging", "true"),
				),
			},
			{
				Config:   testAccNatConfig(name, "updated by tfacc", true),
				PlanOnly: true,
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func testAccNatCheckDestroy(state *terraform.State) error {
	ctx := context.Background()
	client, err := testAccNatRawClient(ctx)
	if err != nil {
		return nil //nolint:nilerr // The test framework already reports destroy failures.
	}

	for _, rs := range state.RootModule().Resources {
		if rs.Type != "unifi_nat" {
			continue
		}
		site := rs.Primary.Attributes["site"]
		if site == "" {
			site = "default"
		}
		if _, err := client.GetNat(ctx, site, rs.Primary.ID); err == nil {
			return fmt.Errorf("unifi_nat %s still exists", rs.Primary.ID)
		} else if _, ok := err.(*ui.NotFoundError); !ok { //nolint:errorlint // the SDK returns this concrete type directly.
			return err
		}
	}
	return nil
}

// testAccLogSiteNatRules logs the NAT rules the site holds before the test
// applies its own. The controller refuses a create it judges a duplicate of a
// stored rule ("duplicate rule_index"), and a migrated site starts with rules
// of its own, so a failed create needs to show what was already there.
func testAccLogSiteNatRules(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	client, err := testAccNatRawClient(ctx)
	if err != nil {
		t.Logf("listing the site's NAT rules: %v", err)
		return
	}
	rules, err := client.ListNat(ctx, testAccDeviceSite())
	if err != nil {
		t.Logf("listing the site's NAT rules: %v", err)
		return
	}
	filterType := func(source *ui.NatSourceFilter, destination *ui.NatDestinationFilter) (string, string) {
		s, d := "", ""
		if source != nil {
			s = util.OrZero(source.FilterType)
		}
		if destination != nil {
			d = util.OrZero(destination.FilterType)
		}
		return s, d
	}
	t.Logf("the site holds %d NAT rule(s) before the test", len(rules))
	for _, r := range rules {
		index := "unset"
		if r.RuleIndex != nil {
			index = fmt.Sprint(*r.RuleIndex)
		}
		source, destination := filterType(r.SourceFilter, r.DestinationFilter)
		t.Logf("site NAT rule %s: type %s, out_interface %q, protocol %s, ip_version %s, "+
			"source %s, destination %s, rule_index %s, is_predefined %t, enabled %t",
			r.ID, util.OrZero(r.Type), util.OrZero(r.OutInterface), util.OrZero(r.Protocol), util.OrZero(r.Version),
			source, destination, index, util.OrZero(r.IsPredefined), util.OrZero(r.Enabled))
	}
}

func testAccNatRawClient(ctx context.Context) (*ui.ApiClient, error) {
	return testAccRawClient(ctx)
}

func testAccNatConfig(name, description string, logging bool) string {
	return fmt.Sprintf(`
resource "unifi_wan" "test" {
  name    = %[1]q
  type    = "dhcp"
  enabled = true
}

resource "unifi_nat" "test" {
  description   = %[2]q
  type          = "MASQUERADE"
  out_interface = unifi_wan.test.id
  protocol      = "all"
  logging       = %[3]t
  rule_index    = 4242

  source_filter = {
    filter_type = "NONE"
  }

  destination_filter = {
    filter_type = "NONE"
  }
}

resource "unifi_nat" "unindexed" {
  description   = "%[1]s-unindexed"
  type          = "MASQUERADE"
  out_interface = unifi_wan.test.id
  protocol      = "all"

  source_filter = {
    filter_type = "NONE"
  }

  destination_filter = {
    filter_type = "NONE"
  }
}
`, name, description, logging)
}

// testAccCheckNatRuleIndexStored checks that the controller holds the
// rule_index state recorded, so a chosen index was sent and not only planned.
func testAccCheckNatRuleIndexStored(name string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s is not in state", name)
		}
		ctx := context.Background()
		client, err := testAccNatRawClient(ctx)
		if err != nil {
			return err
		}
		site := rs.Primary.Attributes["site"]
		if site == "" {
			site = "default"
		}
		rule, err := client.GetNat(ctx, site, rs.Primary.ID)
		if err != nil {
			return err
		}
		if rule.RuleIndex == nil {
			return fmt.Errorf("%s: the controller stored no rule_index", name)
		}
		if got, want := fmt.Sprint(*rule.RuleIndex), rs.Primary.Attributes["rule_index"]; got != want {
			return fmt.Errorf("%s: the controller stored rule_index %s, state holds %s", name, got, want)
		}
		return nil
	}
}

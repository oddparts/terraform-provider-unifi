package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	ui "oddparts.dev/go-unifi/unifi"
)

func TestAccFirewallGroupFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallGroupFrameworkConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_firewall_group.test", "id"),
					resource.TestCheckResourceAttr(
						"unifi_firewall_group.test",
						"name",
						"Test Address Group",
					),
					resource.TestCheckResourceAttr(
						"unifi_firewall_group.test",
						"type",
						"address-group",
					),
					resource.TestCheckResourceAttr("unifi_firewall_group.test", "members.#", "2"),
				),
			},
			{
				ResourceName:      "unifi_firewall_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccFirewallGroupFramework_portGroup(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallGroupFrameworkConfig_portGroup(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_firewall_group.test", "id"),
					resource.TestCheckResourceAttr(
						"unifi_firewall_group.test",
						"name",
						"Test Port Group",
					),
					resource.TestCheckResourceAttr(
						"unifi_firewall_group.test",
						"type",
						"port-group",
					),
					resource.TestCheckResourceAttr("unifi_firewall_group.test", "members.#", "3"),
				),
			},
		},
	})
}

func testAccFirewallGroupFrameworkConfig_basic() string {
	return `
resource "unifi_firewall_group" "test" {
	name = "Test Address Group"
	type = "address-group"
	members = [
		"192.168.1.10",
		"192.168.1.20"
	]
}
`
}

func testAccFirewallGroupFrameworkConfig_portGroup() string {
	return `
resource "unifi_firewall_group" "test" {
	name = "Test Port Group"
	type = "port-group"
	members = [
		"80",
		"443",
		"8080"
	]
}
`
}

func TestAccFirewallGroupList_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallGroupFrameworkConfig_basic(),
			},
			{
				Query: true,
				Config: `
					provider "unifi" {}
					list "unifi_firewall_group" "test" {
						provider = unifi
						config {
							filter {
								name  = "name"
								value = "Test Address Group"
						  }
					  }
					}
				`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast("unifi_firewall_group.test", 1),
				},
			},
		},
	})
}

// TestFirewallGroupEmptyMembersStaysEmpty replaces "empty members produces null
// set". members is Required, so its zero must survive rather than becoming
// null: the practitioner may write `members = []`, and nulling that makes state
// disagree with config.
func TestFirewallGroupEmptyMembersStaysEmpty(t *testing.T) {
	ctx := context.Background()
	spec := firewallGroupKitSpec()
	api := ui.FirewallGroup{ID: "fg2", Name: new("Empty"), GroupType: new("address-group"), GroupMembers: []string{}}

	var model firewallGroupKitModel
	for _, field := range spec.Fields {
		if d := field.ToModel(ctx, &api, &model); d.HasError() {
			t.Fatalf("ToModel(%s): %v", field.WireName(), d)
		}
	}
	if model.Members.IsNull() {
		t.Error("members went null on an empty API list; it is Required, so the empty must survive")
	}
	if n := len(model.Members.Elements()); n != 0 {
		t.Errorf("members holds %d element(s), want an empty set", n)
	}
}

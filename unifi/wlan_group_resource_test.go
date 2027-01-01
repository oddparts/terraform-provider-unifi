package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestAccWLANGroupList_emptyOrSeeded(t *testing.T) {
	skipUnlessServed(t, "WLANGroup")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{{
			Query: true,
			Config: `
provider "unifi" {}
list "unifi_wlan_group" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_wlan_group.test", 0),
			},
		}},
	})
}

func TestAccWLANGroupFramework_basic(t *testing.T) {
	skipUnlessServed(t, "WLANGroup")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_wlan_group" "test" {
  name = "WLAN Group Test"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_wlan_group.test", "id"),
					resource.TestCheckResourceAttr("unifi_wlan_group.test", "name", "WLAN Group Test"),
				),
			},
			{
				Config: `
resource "unifi_wlan_group" "test" {
  name = "WLAN Group Test Updated"
}
`,
				Check: resource.TestCheckResourceAttr(
					"unifi_wlan_group.test", "name", "WLAN Group Test Updated",
				),
			},
			{
				ResourceName:      "unifi_wlan_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

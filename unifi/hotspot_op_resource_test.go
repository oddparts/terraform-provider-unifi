package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestAccHotspotOpList_emptyOrSeeded(t *testing.T) {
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
list "unifi_hotspot_op" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_hotspot_op.test", 0),
			},
		}},
	})
}

func TestAccHotspotOpFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_hotspot_op" "test" {
  name     = "Hotspot Operator Test"
  password = "test-password"
  note     = "front desk"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_hotspot_op.test", "id"),
					resource.TestCheckResourceAttr("unifi_hotspot_op.test", "name", "Hotspot Operator Test"),
					resource.TestCheckResourceAttr("unifi_hotspot_op.test", "note", "front desk"),
				),
			},
			{
				Config: `
resource "unifi_hotspot_op" "test" {
  name     = "Hotspot Operator Test Updated"
  password = "test-password"
  note     = "front desk"
}
`,
				Check: resource.TestCheckResourceAttr(
					"unifi_hotspot_op.test", "name", "Hotspot Operator Test Updated",
				),
			},
			{
				ResourceName:            "unifi_hotspot_op.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"}, // Password is not returned by API
			},
		},
	})
}

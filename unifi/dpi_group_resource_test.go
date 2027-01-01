package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestAccDpiGroupList_emptyOrSeeded(t *testing.T) {
	skipUnlessServed(t, "DpiGroup")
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
list "unifi_dpi_group" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_dpi_group.test", 0),
			},
		}},
	})
}

func TestAccDpiGroupFramework_basic(t *testing.T) {
	skipUnlessServed(t, "DpiGroup")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_dpi_group" "test" {
  name    = "DPI Group Test"
  enabled = true
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_dpi_group.test", "id"),
					resource.TestCheckResourceAttr("unifi_dpi_group.test", "name", "DPI Group Test"),
				),
			},
			{
				Config: `
resource "unifi_dpi_group" "test" {
  name    = "DPI Group Test Updated"
  enabled = true
}
`,
				Check: resource.TestCheckResourceAttr(
					"unifi_dpi_group.test", "name", "DPI Group Test Updated",
				),
			},
			{
				ResourceName:      "unifi_dpi_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

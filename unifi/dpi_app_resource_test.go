package unifi

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestAccDpiAppList_emptyOrSeeded(t *testing.T) {
	skipUnlessServed(t, "DpiApp")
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
list "unifi_dpi_app" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_dpi_app.test", 0),
			},
		}},
	})
}

func TestAccDpiAppFramework_basic(t *testing.T) {
	skipUnlessServed(t, "DpiApp")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_dpi_app" "test" {
  name    = "DPI App Test"
  enabled = true
  log     = false
  blocked = true
  cats    = [4]
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_dpi_app.test", "id"),
					resource.TestCheckResourceAttr("unifi_dpi_app.test", "name", "DPI App Test"),
					resource.TestCheckResourceAttr("unifi_dpi_app.test", "blocked", "true"),
				),
			},
			{
				Config: `
resource "unifi_dpi_app" "test" {
  name    = "DPI App Test Updated"
  enabled = true
  log     = false
  blocked = true
  cats    = [4]
}
`,
				Check: resource.TestCheckResourceAttr(
					"unifi_dpi_app.test", "name", "DPI App Test Updated",
				),
			},
			{
				ResourceName:      "unifi_dpi_app.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

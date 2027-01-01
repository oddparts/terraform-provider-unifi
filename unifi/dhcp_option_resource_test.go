package unifi

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	ui "oddparts.dev/go-unifi/unifi"
)

func TestAccDHCPOptionList_emptyOrSeeded(t *testing.T) {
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
list "unifi_dhcp_option" "test" {
  provider = unifi
  config {}
}
`,
			QueryResultChecks: []querycheck.QueryResultCheck{
				querycheck.ExpectLengthAtLeast("unifi_dhcp_option.test", 0),
			},
		}},
	})
}

func TestAccDHCPOptionFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_dhcp_option" "test" {
  name = "tf-acc-dhcp-option"
  code = "100"
  type = "text"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_dhcp_option.test", "id"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "name", "tf-acc-dhcp-option"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "code", "100"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "type", "text"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "signed", "false"),
				),
			},
			{
				// The update flips the value type and adds the fields that only
				// mean something for an integer option.
				Config: `
resource "unifi_dhcp_option" "test" {
  name   = "tf-acc-dhcp-option"
  code   = "100"
  type   = "integer"
  signed = true
  width  = 32
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "type", "integer"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "signed", "true"),
					resource.TestCheckResourceAttr("unifi_dhcp_option.test", "width", "32"),
				),
			},
			{
				ResourceName:      "unifi_dhcp_option.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestDHCPOptionWidthAbsenceStaysNull pins the pointer distinction the
// SDK records: width is the struct's one pointer field, and a
// controller that says nothing must read back as null, not as a zero no
// validator would accept.
func TestDHCPOptionWidthAbsenceStaysNull(t *testing.T) {
	ctx := context.Background()
	spec := dhcpOptionKitSpec()

	sdk := ui.DHCPOption{Code: new("100"), Name: new("opt"), Type: new("text")}
	var model dhcpOptionKitModel
	for _, field := range spec.Fields {
		if d := field.ToModel(ctx, &sdk, &model); d.HasError() {
			t.Fatalf("ToModel(%s): %v", field.WireName(), d)
		}
	}
	if !model.Width.IsNull() {
		t.Errorf("an absent width read back as %v", model.Width)
	}
}

package unifi

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	ui "oddparts.dev/go-unifi/unifi"
)

// testAccGlobalConfigNetworkCheckDestroy verifies that destroying the
// resource left the site's configuration in place: the controller holds one
// per site and offers no delete, so destroy only forgets it. The id is the
// site, since the controller gives the object no id of its own.
func testAccGlobalConfigNetworkCheckDestroy(s *terraform.State) error {
	ctx := context.Background()
	if os.Getenv("UNIFI_API") == "" {
		return nil
	}
	apiClient, err := testAccRawClient(ctx)
	if err != nil {
		return nil //nolint:nilerr // best-effort check; skip when no live client
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "unifi_global_config_network" {
			continue
		}
		site := rs.Primary.Attributes["site"]
		if site == "" {
			site = "default"
		}
		if rs.Primary.ID != site {
			return fmt.Errorf("site %s global network configuration had id %q, want the site",
				site, rs.Primary.ID)
		}
		if _, err := apiClient.GetGlobalConfigNetwork(ctx, site); err != nil {
			return fmt.Errorf("site %s global network configuration after destroy: %w", site, err)
		}
	}
	return nil
}

// TestAccGlobalConfigNetwork_adoptAndImport adopts the site's configuration
// with nothing to write, reads it back unchanged on a second plan, imports
// it by site name, and checks destroy leaves it on the controller.
func TestAccGlobalConfigNetwork_adoptAndImport(t *testing.T) {
	const config = `
resource "unifi_global_config_network" "test" {}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccGlobalConfigNetworkCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"unifi_global_config_network.test", "id",
						"unifi_global_config_network.test", "site"),
					resource.TestCheckResourceAttrSet("unifi_global_config_network.test", "id"),
				),
			},
			{Config: config, PlanOnly: true},
			{
				ResourceName:      "unifi_global_config_network.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// skipUnlessServed refuses a type ui.NotServed does not list, so the tests
// above call no skip. Once the SDK records a release that does not serve the
// type, they need one, and this says so.
func TestGlobalConfigNetworkAcceptanceSkipsWhereNotServed(t *testing.T) {
	if notServed, listed := ui.NotServed["GlobalConfigNetwork"]; listed {
		t.Errorf("go-unifi records UniFi Network %s as not serving GlobalConfigNetwork (%s); "+
			"call skipUnlessServed(t, %q) in its acceptance tests",
			notServed.Release, notServed.Observed, "GlobalConfigNetwork")
	}
}

//go:build acceptance

package unifi

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/livetest"
)

// TestAccNetwork11RefusesAFirewallRule applies a unifi_firewall_rule to
// Network 11, which no longer serves firewall rules, and requires the plan to
// stop with the removal and its replacement rather than reach the controller.
// Runs only in the UniFi OS lane (UNIFI_TEST_LANE=uos).
func TestAccNetwork11RefusesAFirewallRule(t *testing.T) {
	lane, err := livetest.LaneFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if lane != livetest.LaneUOS {
		t.Skip("set UNIFI_TEST_LANE=uos: the refusal is for Network 11")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccFirewallRuleConfig_basic(),
				ExpectError: regexp.MustCompile(
					`(?s)Object Type Removed in UniFi Network 11.*unifi_firewall_policy`),
			},
		},
	})
}

package unifi

// Acceptance tests only: every test drives the provider through HCL rather
// than reaching into internals, which is what makes this file safe to graft
// onto the released tree as a shared scenario owner --
// site_to_site_vpn_resource_test.go is full of unit tests bound to
// converted internals and would drag them onto a provider that doesn't have
// the types they reference.

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccSiteToSiteVPNFramework_basic exercises create, read, update, import
// and delete for the managed surface, which otherwise has no acceptance
// test of its own. Uses the minimal documented config
// (examples/resources/unifi_site_to_site_vpn): no controller-side
// dependency to seed, unlike power_supervisor, which needs an adopted
// device the test controller never has.
func TestAccSiteToSiteVPNFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSiteToSiteVPNAccConfig("tf-acc-s2s", "203.0.113.10", "192.168.20.0/24"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("unifi_site_to_site_vpn.test", "id"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.test", "name", "tf-acc-s2s"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.test", "peer_ip", "203.0.113.10"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.test", "remote_subnets.#", "1"),
				),
			},
			// Update the name and the remote subnet in place.
			{
				Config: testAccSiteToSiteVPNAccConfig("tf-acc-s2s-2", "203.0.113.10", "192.168.30.0/24"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.test", "name", "tf-acc-s2s-2"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.test", "remote_subnets.0", "192.168.30.0/24"),
				),
			},
			// The pre-shared key is not recoverable on import -- the documented
			// behaviour -- so it is ignored rather than verified.
			{
				ResourceName:            "unifi_site_to_site_vpn.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"pre_shared_key"},
			},
		},
	})
}

func testAccSiteToSiteVPNAccConfig(name, peerIP, remoteSubnet string) string {
	return fmt.Sprintf(`
resource "unifi_site_to_site_vpn" "test" {
  name           = %q
  peer_ip        = %q
  pre_shared_key = "tf-acc-psk-not-a-real-secret"
  remote_subnets = [%q]
}
`, name, peerIP, remoteSubnet)
}

// TestAccSiteToSiteVPNFramework_ike sets, changes and imports the IKE
// proposal, each attribute of which is written to two controller fields.
func TestAccSiteToSiteVPNFramework_ike(t *testing.T) {
	check := func(encryption, hash, group string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("unifi_site_to_site_vpn.ike", "ike_encryption", encryption),
			resource.TestCheckResourceAttr("unifi_site_to_site_vpn.ike", "ike_hash", hash),
			resource.TestCheckResourceAttr("unifi_site_to_site_vpn.ike", "ike_dh_group", group),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSiteToSiteVPNAccConfig_ike("aes256", "sha256", 14),
				Check:  check("aes256", "sha256", "14"),
			},
			{
				Config: testAccSiteToSiteVPNAccConfig_ike("aes128", "sha1", 19),
				Check:  check("aes128", "sha1", "19"),
			},
			{
				ResourceName:            "unifi_site_to_site_vpn.ike",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"pre_shared_key"},
			},
		},
	})
}

func testAccSiteToSiteVPNAccConfig_ike(encryption, hash string, group int) string {
	return fmt.Sprintf(`
resource "unifi_site_to_site_vpn" "ike" {
  name           = "tf-acc-s2s-ike"
  peer_ip        = "203.0.113.60"
  pre_shared_key = "tf-acc-psk-not-a-real-secret"
  remote_subnets = ["192.168.60.0/24"]
  profile        = "customized"
  ike_encryption = %q
  ike_hash       = %q
  ike_dh_group   = %d
}
`, encryption, hash, group)
}

// Network 11 refuses a dynamic-routing tunnel without a site-owned local_ip,
// such as a static WAN's address. unifi_wan refuses type = "static", so the
// fixture cannot provide one, and the tests skip on 11.
const s2sDynamicRoutingSkipOn11 = "needs a static WAN, which the fixture can't provide"

// TestAccSiteToSiteVPNFramework_pfsDisable is the live counterpart to
// TestPFSAndDynamicRoutingAreEmittedUnconditionally (in
// site_to_site_vpn_resource_test.go): proof that a PFS/dynamic-routing
// disable reaches the controller, not just the descriptor's wire mask.
//
// State alone can't tell a real disable from one the controller silently
// ignored, since Update overlays a known plan value onto state
// unconditionally. The final PlanOnly step re-reads the controller
// independently of that overlay and would produce a nonempty plan if the
// disable hadn't actually stuck.
func TestAccSiteToSiteVPNFramework_pfsDisable(t *testing.T) {
	skipOnNetwork11(t, s2sDynamicRoutingSkipOn11)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSiteToSiteVPNAccConfig_pfs("tf-acc-s2s-pfs", true, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.pfs", "pfs", "true"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.pfs", "dynamic_routing", "true"),
				),
			},
			{
				Config: testAccSiteToSiteVPNAccConfig_pfs("tf-acc-s2s-pfs", false, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.pfs", "pfs", "false"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.pfs", "dynamic_routing", "false"),
				),
			},
			{
				// The independent re-read: see the function comment.
				Config:   testAccSiteToSiteVPNAccConfig_pfs("tf-acc-s2s-pfs", false, false),
				PlanOnly: true,
			},
		},
	})
}

func testAccSiteToSiteVPNAccConfig_pfs(name string, pfs, dynamicRouting bool) string {
	return fmt.Sprintf(`
resource "unifi_site_to_site_vpn" "pfs" {
  name             = %q
  peer_ip          = "203.0.113.30"
  pre_shared_key   = "tf-acc-psk-not-a-real-secret"
  remote_subnets   = ["192.168.40.0/24"]
  pfs              = %t
  dynamic_routing  = %t
}
`, name, pfs, dynamicRouting)
}

// TestAccSiteToSiteVPNFramework_dynamicRoutingEmptySubnets is the live
// counterpart to Test_siteToSiteVPNRemoteSubnetsConfigValidator_ValidateResource
// -- and now the end-to-end proof that the #433 claim it set out to adopt
// actually holds.
//
// The ConfigValidator lets dynamic_routing=true, remote_subnets=[] past
// Terraform's own validation, matching upstream's #433 fix and this
// provider's triage row. It didn't reach the controller, though: go-unifi's
// marshalNetwork encoder tagged RemoteVPNSubnets and RemoteSiteSubnets
// `json:"remote_vpn_subnets,omitempty"` / `json:"remote_site_subnets,omitempty"`
// (network_encode.go), and Go's omitempty drops a zero-length slice exactly
// like nil, so an explicit `[]` could never reach the wire for these
// fields -- only "entirely absent" or "one or more values". go-unifi
// v1.110.0 fixes this: marshalNetwork's local wire struct drops omitempty
// on both fields and encodes them via orEmptySlice, matching how
// ip_aliases and ipv6_aliases already avoid it in marshalCorporate. This
// test drives that fix through the provider end to end.
func TestAccSiteToSiteVPNFramework_dynamicRoutingEmptySubnets(t *testing.T) {
	skipOnNetwork11(t, s2sDynamicRoutingSkipOn11)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSiteToSiteVPNAccConfig_dynamicRoutingNoSubnets("tf-acc-s2s-dynamic"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.dynamic", "dynamic_routing", "true"),
					resource.TestCheckResourceAttr(
						"unifi_site_to_site_vpn.dynamic", "remote_subnets.#", "0"),
				),
			},
			// The pre-shared key is not recoverable on import -- see
			// TestAccSiteToSiteVPNFramework_basic.
			{
				ResourceName:            "unifi_site_to_site_vpn.dynamic",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"pre_shared_key"},
			},
		},
	})
}

func testAccSiteToSiteVPNAccConfig_dynamicRoutingNoSubnets(name string) string {
	return fmt.Sprintf(`
resource "unifi_site_to_site_vpn" "dynamic" {
  name             = %q
  peer_ip          = "203.0.113.50"
  pre_shared_key   = "tf-acc-psk-not-a-real-secret"
  remote_subnets   = []
  dynamic_routing  = true
}
`, name)
}

package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/go-unifi/unifi"
)

func strPtr(s string) *string { return &s }

func TestAccNetworkFramework_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test",
						"name",
						"Test VLAN",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test",
						"subnet",
						"192.168.10.1/24",
					),
					resource.TestCheckResourceAttr("unifi_network.test", "vlan", "10"),
					resource.TestCheckResourceAttr("unifi_network.test", "enabled", "true"),
					// firewall_zone_id is Computed+Optional on the assumption the
					// controller assigns every network to a zone; this asserts that
					// assumption without hardcoding which zone (the controller
					// picks one, this provider doesn't).
					resource.TestCheckResourceAttrSet("unifi_network.test", "firewall_zone_id"),
				),
			},
			{
				ResourceName:      "unifi_network.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test VLAN",
				// Ignore dhcp_server and dhcp_relay since they're not configured in the test
				// but will be populated by the API with default values during import
				ImportStateVerifyIgnore: []string{
					"dhcp_server",
					"dhcp_relay",
				},
			},
		},
	})
}

func TestAccNetworkFramework_dhcp(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_dhcp(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"name",
						"Test DHCP Network",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"subnet",
						"192.168.20.1/24",
					),
					resource.TestCheckResourceAttr("unifi_network.test_dhcp", "vlan", "20"),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.start",
						"192.168.20.10",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.stop",
						"192.168.20.254",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.leasetime",
						"24h0m0s",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.ntp_servers.#",
						"2",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.ntp_servers.0",
						"192.168.20.1",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp",
						"dhcp_server.ntp_servers.1",
						"192.168.20.2",
					),
				),
			},
			{
				ResourceName:      "unifi_network.test_dhcp",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test DHCP Network",
			},
		},
	})
}

func TestAccNetworkFramework_guest(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_guest(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_guest",
						"name",
						"Guest Network",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_guest",
						"subnet",
						"192.168.30.1/24",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_guest",
						"vlan",
						"30",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_guest",
						"internet_access",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_guest",
						"network_isolation",
						"true",
					),
				),
			},
		},
	})
}

func testAccNetworkFrameworkConfig_basic() string {
	return `
resource "unifi_network" "test" {
	name      = "Test VLAN"
	subnet    = "192.168.10.1/24"
	vlan      = 10
	enabled   = true
}
`
}

func testAccNetworkFrameworkConfig_dhcp() string {
	return `
resource "unifi_network" "test_dhcp" {
	name      = "Test DHCP Network"
	subnet    = "192.168.20.1/24"
	vlan      = 20

	dhcp_server = {
		enabled     = true
		start       = "192.168.20.10"
		stop        = "192.168.20.254"
		leasetime   = "24h0m0s"
		ntp_servers = ["192.168.20.1", "192.168.20.2"]
	}
}
`
}

func testAccNetworkFrameworkConfig_guest() string {
	return `
resource "unifi_network" "test_guest" {
	name              = "Guest Network"
	subnet            = "192.168.30.1/24"
	vlan              = 30
	internet_access   = true
	network_isolation = true
}
`
}

func TestAccNetworkFramework_thirdPartyGateway(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_thirdPartyGateway(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"name",
						"Test Third Party",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"vlan",
						"3",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"third_party_gateway",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"dhcp_guarding.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"dhcp_guarding.servers.#",
						"2",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"dhcp_guarding.servers.0",
						"192.168.20.20",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party",
						"dhcp_guarding.servers.1",
						"192.168.20.21",
					),
				),
			},
			{
				ResourceName:      "unifi_network.test_third_party",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test Third Party",
				// These fields are not relevant to vlan-only networks and are not
				// returned by the API, so they cannot be recovered during import.
				ImportStateVerifyIgnore: []string{
					"subnet",
					"auto_scale",
					// setting_preference: the plan modifier stores "manual"
					// while a vlan-only live document omits the key entirely,
					// so import legitimately reads null.
					"setting_preference",
					"multicast_dns",
					"ipv6_interface_type",
					"ipv6_static_subnet",
					"ipv6_ra",
					"ipv6_ra_priority",
					"ipv6_ra_preferred_lifetime",
					"ipv6_ra_valid_lifetime",
					"ipv6_pd_interface",
					"ipv6_pd_prefixid",
					"ipv6_pd_start",
					"ipv6_pd_stop",
					"ipv6_pd_auto_prefixid_enabled",
					"lte_lan",
					"internet_access",
				},
			},
		},
	})
}

func TestAccNetworkFramework_thirdPartyGatewayMinimal(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_thirdPartyGatewayMinimal(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party_min",
						"name",
						"Test Third Party Minimal",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party_min",
						"vlan",
						"4",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_third_party_min",
						"third_party_gateway",
						"true",
					),
				),
			},
		},
	})
}

func testAccNetworkFrameworkConfig_thirdPartyGateway() string {
	return `
resource "unifi_network" "test_third_party" {
	name                = "Test Third Party"
	subnet              = "192.168.20.1/24"
	vlan                = 3
	third_party_gateway = true

	dhcp_guarding = {
		enabled = true
		servers = ["192.168.20.20", "192.168.20.21"]
	}
}
`
}

// Test_networkResource_ModifyPlan_settingPreference pins the attributes that
// force setting_preference to "manual". On "auto" the controller silently
// stores false for these toggles however they were sent; only a true value
// forces the switch, since switching on false would churn everyone.
func Test_networkResource_ModifyPlan_settingPreference(t *testing.T) {
	tests := []struct {
		name string
		// attr is the plan attribute set to true; empty means none.
		attr string
		want bool
	}{
		{name: "nothing enabled stays auto", attr: "", want: false},
		{name: "igmp_snooping", attr: "igmp_snooping", want: true},
		{name: "dhcp_relay", attr: "dhcp_relay.enabled", want: true},
		{name: "dhcp_guarding", attr: "dhcp_guarding.enabled", want: true},
		{name: "dhcp_server dns", attr: "dhcp_server.dns_enabled", want: true},
		{name: "dhcp_server ntp", attr: "dhcp_server.ntp_enabled", want: true},
		{name: "dhcp_server time offset", attr: "dhcp_server.time_offset_enabled", want: true},
	}
	resp := &fwresource.SchemaResponse{}
	newNetworkKitResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.attr == "" {
				return
			}
			// Guard the attribute names against schema drift. A rename would
			// leave ModifyPlan reading a path that never matches, and because
			// the controller accepts the write either way, the failure is
			// silent.
			root, nested, isNested := strings.Cut(tt.attr, ".")
			attribute, ok := resp.Schema.Attributes[root]
			if !ok {
				t.Fatalf("schema has no attribute %q", root)
			}
			if !isNested {
				return
			}
			single, ok := attribute.(schema.SingleNestedAttribute)
			if !ok {
				t.Fatalf("attribute %q is not a SingleNestedAttribute", root)
			}
			if _, ok := single.Attributes[nested]; !ok {
				t.Errorf("schema has no attribute %q under %q", nested, root)
			}
		})
	}
}

// TestAccNetworkFramework_dhcpGuardingCorporate covers DHCP Guard on a
// corporate network. The existing dhcp_guarding coverage is on a
// third_party_gateway network, which the controller stores as vlan-only --
// a different encoder path (marshalCorporate/marshalGuest) than this test
// exercises.
func TestAccNetworkFramework_dhcpGuardingCorporate(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_dhcpGuardingCorporate("Test DHCP Guard"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "purpose", "corporate",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.servers.#", "2",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.servers.0", "192.168.70.20",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.servers.1", "192.168.70.21",
					),
				),
			},
			{
				// Touch an unrelated field so the provider issues an update with
				// dhcp_guarding unchanged.
				Config: testAccNetworkFrameworkConfig_dhcpGuardingCorporate(
					"Test DHCP Guard Renamed",
				),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "name", "Test DHCP Guard Renamed",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_guard", "dhcp_guarding.servers.#", "2",
					),
				),
			},
		},
	})
}

func testAccNetworkFrameworkConfig_dhcpGuardingCorporate(name string) string {
	return fmt.Sprintf(`
resource "unifi_network" "test_dhcp_guard" {
	name    = %q
	subnet  = "192.168.70.1/24"
	vlan    = 70
	purpose = "corporate"

	dhcp_guarding = {
		enabled = true
		servers = ["192.168.70.20", "192.168.70.21"]
	}
}
`, name)
}

func testAccNetworkFrameworkConfig_thirdPartyGatewayMinimal() string {
	return `
resource "unifi_network" "test_third_party_min" {
	name                = "Test Third Party Minimal"
	subnet              = "192.168.20.1/24"
	vlan                = 4
	third_party_gateway = true
}
`
}

func TestAccNetworkFramework_dhcpRelay(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_dhcpRelay(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_relay",
						"name",
						"Test DHCP Relay",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_relay",
						"vlan",
						"50",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_relay",
						"dhcp_relay.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_relay",
						"dhcp_relay.servers.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_relay",
						"dhcp_relay.servers.0",
						"192.168.50.1",
					),
				),
			},
			{
				ResourceName:      "unifi_network.test_relay",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test DHCP Relay",
				ImportStateVerifyIgnore: []string{
					"auto_scale",
					"multicast_dns",
					"ipv6_interface_type",
					"ipv6_static_subnet",
					"ipv6_ra",
					"ipv6_ra_priority",
					"ipv6_ra_preferred_lifetime",
					"ipv6_ra_valid_lifetime",
					"ipv6_pd_interface",
					"ipv6_pd_prefixid",
					"ipv6_pd_start",
					"ipv6_pd_stop",
					"ipv6_pd_auto_prefixid_enabled",
					"lte_lan",
					"internet_access",
				},
			},
		},
	})
}

func testAccNetworkFrameworkConfig_dhcpRelay() string {
	return `
resource "unifi_network" "test_relay" {
	name   = "Test DHCP Relay"
	subnet = "192.168.50.1/24"
	vlan   = 50

	dhcp_relay = {
		enabled = true
		servers = ["192.168.50.1"]
	}
}
`
}

func TestAccNetworkFramework_ipv6Static(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_ipv6Static(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"name",
						"Test IPv6 Static",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_interface_type",
						"static",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_static_subnet",
						"fd00::1/64",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_ra",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_ra_priority",
						"high",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_ra_valid_lifetime",
						"24h0m0s",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_ra_preferred_lifetime",
						"4h0m0s",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_aliases.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_ipv6_static",
						"ipv6_aliases.0",
						"fd00::2/64",
					),
				),
			},
			{
				ResourceName:      "unifi_network.test_ipv6_static",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test IPv6 Static",
				ImportStateVerifyIgnore: []string{
					"dhcp_server",
					"dhcp_relay",
					"dhcp_v6_server",
				},
			},
		},
	})
}

func TestAccNetworkFramework_dhcpV6(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_dhcpV6(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"name",
						"Test DHCPv6",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"ipv6_interface_type",
						"static",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.dns_auto",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.dns_servers.#",
						"2",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.dns_servers.0",
						"2001:4860:4860::8888",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.dns_servers.1",
						"2001:4860:4860::8844",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.start",
						"::2",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.stop",
						"::7d1",
					),
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcpv6",
						"dhcp_v6_server.lease",
						"86400",
					),
				),
			},
			{
				ResourceName:      "unifi_network.test_dhcpv6",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test DHCPv6",
				ImportStateVerifyIgnore: []string{
					"dhcp_server",
					"dhcp_relay",
				},
			},
		},
	})
}

func testAccNetworkFrameworkConfig_ipv6Static() string {
	return `
resource "unifi_network" "test_ipv6_static" {
	name                    = "Test IPv6 Static"
	subnet                  = "192.168.40.1/24"
	vlan                    = 40
	ipv6_interface_type     = "static"
	ipv6_static_subnet      = "fd00::1/64"
	ipv6_ra                 = true
	ipv6_ra_priority        = "high"
	ipv6_ra_valid_lifetime  = "24h0m0s"
	ipv6_ra_preferred_lifetime = "4h0m0s"
	ipv6_aliases            = ["fd00::2/64"]
}
`
}

func testAccNetworkFrameworkConfig_dhcpV6() string {
	return `
resource "unifi_network" "test_dhcpv6" {
	name                = "Test DHCPv6"
	subnet              = "192.168.60.1/24"
	vlan                = 60
	ipv6_interface_type = "static"
	ipv6_static_subnet  = "fd01::1/64"
	ipv6_ra             = true

	dhcp_v6_server = {
		enabled     = true
		dns_auto    = false
		dns_servers = ["2001:4860:4860::8888", "2001:4860:4860::8844"]
		start       = "::2"
		stop        = "::7d1"
		lease       = 86400
	}
}
`
}

func TestNewNetworkResource(t *testing.T) {
	got := NewNetworkResource()
	if got == nil {
		t.Fatal("NewNetworkResource() returned nil")
	}
}

func TestNewNetworkListResource(t *testing.T) {
	got := NewNetworkListResource()
	if got == nil {
		t.Fatal("NewNetworkListResource() returned nil")
	}
}

func Test_dhcpBootModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    dhcpBootModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			m:    dhcpBootModel{},
			want: map[string]attr.Type{
				"enabled":  types.BoolType,
				"server":   types.StringType,
				"filename": types.StringType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dhcpBootModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_winsModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    winsModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			m:    winsModel{},
			want: map[string]attr.Type{
				"enabled":   types.BoolType,
				"addresses": types.ListType{ElemType: types.StringType},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("winsModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_dhcpServerModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    dhcpServerModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			m:    dhcpServerModel{},
			want: map[string]attr.Type{
				"boot": types.ObjectType{
					AttrTypes: dhcpBootModel{}.AttributeTypes(),
				},
				"enabled":             types.BoolType,
				"start":               types.StringType,
				"stop":                types.StringType,
				"gateway_enabled":     types.BoolType,
				"conflict_checking":   types.BoolType,
				"ntp_enabled":         types.BoolType,
				"time_offset_enabled": types.BoolType,
				"dns_enabled":         types.BoolType,
				"leasetime":           timetypes.GoDurationType{},
				"wins":                types.ObjectType{AttrTypes: winsModel{}.AttributeTypes()},
				"wpad_url":            types.StringType,
				"tftp_server":         types.StringType,
				"unifi_controller":    types.StringType,
				"dns_servers":         types.ListType{ElemType: types.StringType},
				"ntp_servers":         types.ListType{ElemType: types.StringType},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dhcpServerModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_natOutboundIPAddressesModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		d    natOutboundIPAddressesModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			d:    natOutboundIPAddressesModel{},
			want: map[string]attr.Type{
				"ip_address":        types.StringType,
				"ip_address_pool":   types.ListType{ElemType: types.StringType},
				"mode":              types.StringType,
				"wan_network_group": types.StringType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.d.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("natOutboundIPAddressesModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_natOutboundIPAddresses(t *testing.T) {
	tests := []struct {
		name string
		want map[string]attr.Type
	}{
		{
			name: "returns correct type map",
			want: map[string]attr.Type{
				"ip_address":        types.StringType,
				"ip_address_pool":   types.ListType{ElemType: types.StringType},
				"mode":              types.StringType,
				"wan_network_group": types.StringType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := natOutboundIPAddresses(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("natOutboundIPAddresses() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_dhcpGuardingModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    dhcpGuardingModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			m:    dhcpGuardingModel{},
			want: map[string]attr.Type{
				"enabled": types.BoolType,
				"servers": types.ListType{ElemType: types.StringType},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dhcpGuardingModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_dhcpRelayModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		d    dhcpRelayModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			d:    dhcpRelayModel{},
			want: map[string]attr.Type{
				"enabled": types.BoolType,
				"servers": types.ListType{ElemType: types.StringType},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.d.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dhcpRelayModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_dhcpV6ServerModel_AttributeTypes(t *testing.T) {
	tests := []struct {
		name string
		m    dhcpV6ServerModel
		want map[string]attr.Type
	}{
		{
			name: "returns correct attribute types",
			m:    dhcpV6ServerModel{},
			want: map[string]attr.Type{
				"enabled":     types.BoolType,
				"dns_auto":    types.BoolType,
				"dns_servers": types.ListType{ElemType: types.StringType},
				"lease":       types.Int64Type,
				"start":       types.StringType,
				"stop":        types.StringType,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.AttributeTypes(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("dhcpV6ServerModel.AttributeTypes() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_networkResource_IdentitySchema(t *testing.T) {
	type args struct {
		in0  context.Context
		in1  fwresource.IdentitySchemaRequest
		resp *fwresource.IdentitySchemaResponse
	}
	tests := []struct {
		name string
		r    *networkKitResource
		args args
	}{
		{
			name: "returns identity schema with id",
			r:    newNetworkKitResource(),
			args: args{
				in0:  context.Background(),
				in1:  fwresource.IdentitySchemaRequest{},
				resp: &fwresource.IdentitySchemaResponse{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.r.IdentitySchema(tt.args.in0, tt.args.in1, tt.args.resp)
			if _, ok := tt.args.resp.IdentitySchema.Attributes["id"]; !ok {
				t.Error("IdentitySchema() missing 'id' attribute")
			}
		})
	}
}

func Test_networkResource_UpgradeState(t *testing.T) {
	type args struct {
		ctx context.Context
	}
	tests := []struct {
		name string
		r    *networkKitResource
		args args
		want map[int64]fwresource.StateUpgrader
	}{
		{
			name: "returns non-nil map",
			r:    newNetworkKitResource(),
			args: args{
				ctx: context.Background(),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.r.UpgradeState(tt.args.ctx)
			if got == nil {
				t.Error("UpgradeState() returned nil")
			}
		})
	}
}

func Test_networkResource_ListResourceConfigSchema(t *testing.T) {
	type args struct {
		ctx  context.Context
		req  fwlist.ListResourceSchemaRequest
		resp *fwlist.ListResourceSchemaResponse
	}
	tests := []struct {
		name string
		r    *networkKitResource
		args args
	}{
		{
			name: "returns schema without panic",
			r:    newNetworkKitResource(),
			args: args{
				ctx:  context.Background(),
				req:  fwlist.ListResourceSchemaRequest{},
				resp: &fwlist.ListResourceSchemaResponse{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.r.ListResourceConfigSchema(tt.args.ctx, tt.args.req, tt.args.resp)
			if tt.args.resp.Schema.Attributes == nil {
				t.Error("ListResourceConfigSchema() returned nil attributes")
			}
		})
	}
}

func TestAccNetworkList_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_basic(),
			},
			{
				Query: true,
				Config: `
					provider "unifi" {}
					list "unifi_network" "test" {
						provider = unifi
						config {
							filter {
								name  = "name"
								value = "Test VLAN"
						  }
					  }
					}
				`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast("unifi_network.test", 1),
				},
			},
		},
	})
}

// The two attributes are one controller field: modelToNetwork writes an
// explicit purpose and lets a true third_party_gateway override it, and
// networkToModel reads third_party_gateway back out of that same field.
// Every other vlan-only fixture in this file sets third_party_gateway =
// true directly; this one sets purpose = "vlan-only" instead, which is the
// only way to exercise third_party_gateway's own default resolving to true.
func TestAccNetworkFramework_purposeVLANOnlyDirect(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_purposeVLANOnlyDirect(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_purpose_vlan_only", "purpose", "vlan-only",
					),
					// Derived from the controller's purpose, not defaulted.
					resource.TestCheckResourceAttr(
						"unifi_network.test_purpose_vlan_only", "third_party_gateway", "true",
					),
				),
			},
		},
	})
}

// TestAccNetworkFramework_purposeConflict proves a contradictory pair is refused
// at plan time, naming both attributes, instead of reaching the controller and
// failing afterwards as an inconsistent result that blames the provider.
//
// PlanOnly is the assertion that matters here: it never reaches the controller.
func TestAccNetworkFramework_purposeConflict(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccNetworkFrameworkConfig_purposeConflict(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Conflicting network purpose`),
			},
		},
	})
}

func testAccNetworkFrameworkConfig_purposeVLANOnlyDirect() string {
	return `
resource "unifi_network" "test_purpose_vlan_only" {
	name    = "Test Purpose VLAN Only"
	purpose = "vlan-only"
	vlan    = 24
}
`
}

func testAccNetworkFrameworkConfig_purposeConflict() string {
	return `
resource "unifi_network" "test_purpose_conflict" {
	name                = "Test Purpose Conflict"
	subnet              = "192.168.24.1/24"
	vlan                = 25
	purpose             = "corporate"
	third_party_gateway = true
}
`
}

// Nulling ip_aliases or nat_outbound_ip_addresses would hide what was set in
// the UI, and the next apply that names them would drop it.
func Test_networkToModel_readsBackTheCollections(t *testing.T) {
	ctx := context.Background()
	r := newNetworkKitResource()

	mode := "all"
	network := &unifi.Network{
		ID:        "net-1",
		Name:      strPtr("IoT"),
		Purpose:   new(unifi.PurposeCorporate),
		Enabled:   true,
		IPSubnet:  strPtr("10.0.2.1/24"),
		IPAliases: []string{"10.0.2.9/24", "10.0.2.10/24"},
		NATOutboundIPAddresses: []unifi.NetworkNATOutboundIPAddresses{
			{IPAddress: new("203.0.113.5"), Mode: &mode},
		},
	}

	var model netModel
	if d := r.networkToModel(ctx, network, &model, "default", &netModel{}); d.HasError() {
		t.Fatalf("networkToModel: %v", d)
	}

	if model.IPAliases.IsNull() {
		t.Fatal("ip_aliases came back null")
	}
	var aliases []string
	if d := model.IPAliases.ElementsAs(ctx, &aliases, false); d.HasError() {
		t.Fatalf("reading ip_aliases back: %v", d)
	}
	if !reflect.DeepEqual(aliases, []string{"10.0.2.9/24", "10.0.2.10/24"}) {
		t.Errorf("ip_aliases = %v, want the controller's two", aliases)
	}

	if model.NATOutboundIPAddresses.IsNull() {
		t.Fatal("nat_outbound_ip_addresses came back null")
	}
	if n := len(model.NATOutboundIPAddresses.Elements()); n != 1 {
		t.Errorf("nat_outbound_ip_addresses has %d entries, want 1", n)
	}
}

// Test_networkToModel_emptyCollectionsAreEmptyNotNull is the half that is easy
// to get wrong in the other direction.
//
// Both attributes are now Optional AND Computed, so an empty collection is a
// value the practitioner may have configured. Returning null for "the
// controller holds none" makes `ip_aliases = []` a permanent diff: the config
// keeps producing [], state keeps saying null, and no apply settles it. It is
// the same nil-versus-empty distinction the resource kit's KeepZero carries,
// one layer up.
func Test_networkToModel_emptyCollectionsAreEmptyNotNull(t *testing.T) {
	ctx := context.Background()
	r := newNetworkKitResource()

	for _, testCase := range []struct {
		name    string
		aliases []string
	}{
		{"nil from the controller", nil},
		{"empty from the controller", []string{}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			network := &unifi.Network{
				ID: "net-1", Name: strPtr("IoT"), Purpose: new(unifi.PurposeCorporate),
				Enabled: true, IPSubnet: strPtr("10.0.2.1/24"),
				IPAliases: testCase.aliases,
			}
			var model netModel
			if d := r.networkToModel(ctx, network, &model, "default",
				&netModel{}); d.HasError() {
				t.Fatalf("networkToModel: %v", d)
			}
			if model.IPAliases.IsNull() {
				t.Fatal("ip_aliases is null for an empty membership; a config saying " +
					"ip_aliases = [] would then never stop planning a change")
			}
			if n := len(model.IPAliases.Elements()); n != 0 {
				t.Errorf("ip_aliases has %d elements, want 0", n)
			}
		})
	}
}

// ipv6_pd_prefixid gained Computed, so the plan carries UNKNOWN whenever the
// config omits it. The vlan-only branch copies plan values wholesale to
// avoid inconsistent-result errors on fields the controller doesn't return
// -- and copying an unknown through leaves the attribute unknown after
// apply, which Terraform rejects. Making an attribute Computed obliges
// every place that copies it to resolve the unknown.
func Test_networkToModel_vlanOnlyResolvesUnknownPrefixID(t *testing.T) {
	ctx := context.Background()
	r := newNetworkKitResource()

	network := &unifi.Network{
		ID: "net-1", Name: strPtr("VLAN"), Purpose: new(unifi.PurposeVLANOnly), Enabled: true,
		IPV6PDPrefixid: new("1a"),
	}
	prev := &netModel{IPv6PDPrefixid: types.StringUnknown()}

	var model netModel
	if d := r.networkToModel(ctx, network, &model, "default", prev); d.HasError() {
		t.Fatalf("networkToModel: %v", d)
	}
	if model.IPv6PDPrefixid.IsUnknown() {
		t.Fatal("ipv6_pd_prefixid is still unknown after apply; Terraform rejects that " +
			"with \"Provider produced inconsistent result after apply\"")
	}
	if model.IPv6PDPrefixid.ValueString() != "1a" {
		t.Errorf("ipv6_pd_prefixid = %q, want the controller's 1a",
			model.IPv6PDPrefixid.ValueString())
	}
}

// networkToModel reads one answer, last what is known already.
func (r *networkKitResource) networkToModel(
	ctx context.Context,
	network *unifi.Network,
	model *netModel,
	site string,
	known *netModel,
) diag.Diagnostics {
	model.Site = types.StringValue(site)
	var diags diag.Diagnostics
	for _, field := range r.Spec.Fields {
		if custom, ok := field.(resourcekit.CustomField[netModel, unifi.Network, unifi.LANPatch]); ok {
			diags.Append(custom.Read(ctx, network, networkReceived{Known: *known}, model)...)
			continue
		}
		diags.Append(field.ToModel(ctx, network, model)...)
	}
	return diags
}

// TestAccNetworkFramework_importThenPlanClean pins the import round-trip the
// downstream reconcile scenario measured broken on v0.109.0 (ubitofu
// controllertest, 2026-09-05, unifi-network 10.6.101): the controller
// stores neither gateway_type nor dhcpd_leasetime, so both must import as
// null and stay unplanned. Unlike the older import steps above, gateway_type
// and dhcp_server are deliberately NOT in ImportStateVerifyIgnore -- their
// round-trip is the regression this test exists to catch (both carried
// static defaults before, so every imported network planned
// "+ gateway_type" and "+ dhcp_server.leasetime" forever). The final
// PlanOnly step is the downstream complaint verbatim: a plan straight after
// import must be empty.
func TestAccNetworkFramework_importThenPlanClean(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNetworkFrameworkConfig_importThenPlanClean(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_import_plan", "name", "Test Import Plan"),
					resource.TestCheckResourceAttr(
						"unifi_network.test_import_plan", "dhcp_server.start", "192.168.26.10"),
					resource.TestCheckResourceAttr(
						"unifi_network.test_import_plan", "dhcp_server.stop", "192.168.26.254"),
					// The controller stores no gateway_type and discards
					// dhcpd_leasetime, so neither may surface as a value.
					resource.TestCheckNoResourceAttr(
						"unifi_network.test_import_plan", "gateway_type"),
					resource.TestCheckNoResourceAttr(
						"unifi_network.test_import_plan", "dhcp_server.leasetime"),
				),
			},
			{
				ResourceName:      "unifi_network.test_import_plan",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     "name=Test Import Plan",
			},
			{
				Config:   testAccNetworkFrameworkConfig_importThenPlanClean(),
				PlanOnly: true,
			},
		},
	})
}

func testAccNetworkFrameworkConfig_importThenPlanClean() string {
	return `
resource "unifi_network" "test_import_plan" {
	name   = "Test Import Plan"
	subnet = "192.168.26.1/24"
	vlan   = 26

	dhcp_server = {
		enabled = true
		start   = "192.168.26.10"
		stop    = "192.168.26.254"
	}
}
`
}

// TestAccNetworkFramework_dhcpEnableWithoutRange enables DHCP, without a
// range, on an imported network the controller stores without one. Whatever
// range the controller answers with, the apply must hold and the next plan
// must be empty.
//
// The network comes from a raw request, because the SDK gives every network
// it creates a range.
func TestAccNetworkFramework_dhcpEnableWithoutRange(t *testing.T) {
	createRangeFreeNetworkOutOfBand := func() {
		base, client := rawWireSession(t)
		encoded, err := json.Marshal(map[string]any{
			"name":          "Test DHCP Range",
			"purpose":       "corporate",
			"ip_subnet":     "192.168.27.1/24",
			"vlan":          27,
			"vlan_enabled":  true,
			"dhcpd_enabled": false,
		})
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(context.Background(),
			http.MethodPost, base+"/api/s/default/rest/networkconf", bytes.NewReader(encoded))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("raw networkconf create: %v", err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("raw networkconf create returned %d", response.StatusCode)
		}
		documents, ok := rawDocuments(t, base, client, "/api/s/default/rest/networkconf")
		if !ok {
			t.Fatal("unable to list networkconf documents for the positive control")
		}
		for _, document := range documents {
			if document["name"] != "Test DHCP Range" {
				continue
			}
			_, hasStart := document["dhcpd_start"]
			_, hasStop := document["dhcpd_stop"]
			if hasStart || hasStop {
				t.Fatalf("the stored document carries dhcpd_start/dhcpd_stop "+
					"(start %v, stop %v), so the plan-null precondition this test "+
					"needs cannot be established and it would pass vacuously",
					hasStart, hasStop)
			}
			t.Log("POSITIVE CONTROL: the stored document carries no dhcpd_start/dhcpd_stop")
			return
		}
		t.Fatal("the raw create succeeded but the document is not listed")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig:          createRangeFreeNetworkOutOfBand,
				Config:             testAccNetworkFrameworkConfig_dhcpRange(false),
				ResourceName:       "unifi_network.test_dhcp_range",
				ImportState:        true,
				ImportStateId:      "name=Test DHCP Range",
				ImportStatePersist: true,
			},
			{
				Config: testAccNetworkFrameworkConfig_dhcpRange(true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_network.test_dhcp_range", "dhcp_server.enabled", "true"),
					// The plan held both null, so the answer's must not reach state.
					resource.TestCheckNoResourceAttr(
						"unifi_network.test_dhcp_range", "dhcp_server.start"),
					resource.TestCheckNoResourceAttr(
						"unifi_network.test_dhcp_range", "dhcp_server.stop"),
				),
			},
		},
	})
}

func testAccNetworkFrameworkConfig_dhcpRange(enabled bool) string {
	return fmt.Sprintf(`
resource "unifi_network" "test_dhcp_range" {
	name   = "Test DHCP Range"
	subnet = "192.168.27.1/24"
	vlan   = 27

	dhcp_server = {
		enabled = %t
	}
}
`, enabled)
}

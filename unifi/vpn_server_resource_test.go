package unifi

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"oddparts.dev/go-unifi/unifi"
)

func TestAccVPNServer_wireguard_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-wg-server",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"subnet",
						"10.100.0.1/24",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"wireguard.port",
						"51820",
					),
				),
			},
			{
				ResourceName:      "unifi_vpn_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"wireguard.private_key",
				},
			},
		},
	})
}

func TestAccVPNServer_wireguard_update(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_update_before(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-wg-update",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"subnet",
						"10.101.0.1/24",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"wireguard.port",
						"51820",
					),
				),
			},
			{
				Config: testAccVPNServerConfig_wireguard_update_after(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-wg-update-renamed",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"subnet",
						"10.102.0.1/24",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"wireguard.port",
						"51821",
					),
				),
			},
		},
	})
}

func TestAccVPNServer_wireguard_with_dns(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_with_dns_servers(
					"8.8.8.8", "8.8.4.4", "1.1.1.1",
				),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "name", "tfacc-wg-dns"),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "dns.enabled", "true"),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "dns.servers.#", "3"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"dns.servers.0",
						"8.8.8.8",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"dns.servers.1",
						"8.8.4.4",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"dns.servers.2",
						"1.1.1.1",
					),
				),
			},
			{
				ResourceName:      "unifi_vpn_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"wireguard.private_key",
				},
			},
			{
				// A server the config drops must be cleared on the controller,
				// not merely left out of state: the two slots holding
				// "8.8.4.4" and "1.1.1.1" have to come back empty, or the read
				// below shows the stale, compacted leftovers instead of one.
				Config: testAccVPNServerConfig_wireguard_with_dns_servers("8.8.8.8"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "dns.servers.#", "1"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"dns.servers.0",
						"8.8.8.8",
					),
				),
			},
			{
				// servers = [] clears the last slot too. The framework's own
				// post-apply plan check is what proves this doesn't perpetually
				// re-plan: an empty list reading back as null (Optional, not
				// Computed) would show a diff on every following plan even
				// though nothing changed.
				Config: testAccVPNServerConfig_wireguard_with_dns_servers(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "dns.servers.#", "0"),
				),
			},
		},
	})
}

func TestAccVPNServer_wireguard_disabled(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_disabled(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-wg-disabled",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "enabled", "false"),
				),
			},
		},
	})
}

func TestAccVPNServer_l2tp_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_l2tp_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-l2tp-server",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"subnet",
						"10.110.0.1/24",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"l2tp.allow_weak_ciphers",
						"false",
					),
				),
			},
			{
				ResourceName:      "unifi_vpn_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"l2tp.pre_shared_key",
					"radiusprofile_id",
				},
			},
		},
	})
}

func TestAccVPNServer_l2tp_update(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_l2tp_update_before(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-l2tp-update",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"l2tp.allow_weak_ciphers",
						"false",
					),
				),
			},
			{
				Config: testAccVPNServerConfig_l2tp_update_after(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-l2tp-update-renamed",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"l2tp.allow_weak_ciphers",
						"true",
					),
				),
			},
		},
	})
}

func TestAccVPNServer_openvpn_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_openvpn_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-ovpn-server",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"subnet",
						"10.120.0.1/24",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "openvpn.port", "1194"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"openvpn.mode",
						"server",
					),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"openvpn.encryption_cipher",
						"AES_256_CBC",
					),
				),
			},
			{
				ResourceName:      "unifi_vpn_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"radiusprofile_id",
					"openvpn.server_crt",
					"openvpn.server_key",
					"openvpn.dh_key",
					"openvpn.shared_client_key",
					"openvpn.shared_client_crt",
					"openvpn.auth_key",
					"openvpn.ca_crt",
					"openvpn.ca_key",
				},
			},
		},
	})
}

func TestAccVPNServer_openvpn_update(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_openvpn_update_before(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-ovpn-update",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "openvpn.port", "1194"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"openvpn.encryption_cipher",
						"AES_256_CBC",
					),
				),
			},
			{
				Config: testAccVPNServerConfig_openvpn_update_after(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"name",
						"tfacc-ovpn-update-renamed",
					),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "openvpn.port", "1195"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"openvpn.encryption_cipher",
						"AES_256_CBC",
					),
				),
			},
		},
	})
}

// Another type replaces the server, and the new one gets its own type's port.
func TestAccVPNServer_type_change(t *testing.T) {
	replaced := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("unifi_vpn_server.test", plancheck.ResourceActionReplace),
	}}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: testAccVPNServerConfig_openvpn_basic()},
			{
				Config:           testAccVPNServerConfig_wireguard_basic(),
				ConfigPlanChecks: replaced,
				Check:            resource.TestCheckResourceAttr("unifi_vpn_server.test", "wireguard.port", "51820"),
			},
			{
				Config:           testAccVPNServerConfig_l2tp_basic(),
				ConfigPlanChecks: replaced,
				Check:            resource.TestCheckNoResourceAttr("unifi_vpn_server.test", "wireguard.port"),
			},
		},
	})
}

func TestAccVPNServer_wireguard_custom_wan(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_custom_wan(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "name", "tfacc-wg-wan"),
					resource.TestCheckResourceAttr("unifi_vpn_server.test", "wan.ip", "any"),
					resource.TestCheckResourceAttr(
						"unifi_vpn_server.test",
						"wan.interface",
						"wan2",
					),
				),
			},
			{
				ResourceName:      "unifi_vpn_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"wireguard.private_key",
				},
			},
		},
	})
}

// --- Config helper functions ---

func testAccVPNServerConfig_wireguard_basic() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-server"
  subnet = "10.100.0.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
  }
}
`
}

func testAccVPNServerConfig_wireguard_update_before() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-update"
  subnet = "10.101.0.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51820
  }
}
`
}

func testAccVPNServerConfig_wireguard_update_after() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-update-renamed"
  subnet = "10.102.0.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51821
  }
}
`
}

// testAccVPNServerConfig_wireguard_with_dns_servers parameterizes the DNS
// acceptance config on the server list, so the same config builds both the
// initial create and a later update that drops some of them.
func testAccVPNServerConfig_wireguard_with_dns_servers(servers ...string) string {
	quoted := make([]string, len(servers))
	for i, server := range servers {
		quoted[i] = fmt.Sprintf("%q", server)
	}
	return fmt.Sprintf(`
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-dns"
  subnet = "10.103.0.1/24"

  dns = {
    servers = [%s]
  }

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
  }
}
`, strings.Join(quoted, ", "))
}

func testAccVPNServerConfig_wireguard_disabled() string {
	return `
resource "unifi_vpn_server" "test" {
  name    = "tfacc-wg-disabled"
  subnet  = "10.104.0.1/24"
  enabled = false

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
  }
}
`
}

func testAccVPNServerConfig_l2tp_basic() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-l2tp-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name             = "tfacc-l2tp-server"
  subnet           = "10.110.0.1/24"
  radiusprofile_id = unifi_radius_profile.test.id

  l2tp = {
    pre_shared_key = "tfacc-l2tp-psk-secret"
  }
}
`
}

func testAccVPNServerConfig_l2tp_update_before() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-l2tp-upd-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name             = "tfacc-l2tp-update"
  subnet           = "10.111.0.1/24"
  radiusprofile_id = unifi_radius_profile.test.id

  l2tp = {
    pre_shared_key     = "tfacc-l2tp-psk-secret"
    allow_weak_ciphers = false
  }
}
`
}

func testAccVPNServerConfig_l2tp_update_after() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-l2tp-upd-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name             = "tfacc-l2tp-update-renamed"
  subnet           = "10.111.0.1/24"
  radiusprofile_id = unifi_radius_profile.test.id

  l2tp = {
    pre_shared_key     = "tfacc-l2tp-psk-secret"
    allow_weak_ciphers = true
  }
}
`
}

func testAccVPNServerConfig_openvpn_basic() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-ovpn-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name              = "tfacc-ovpn-server"
  subnet            = "10.120.0.1/24"
  radiusprofile_id  = unifi_radius_profile.test.id

  openvpn = {}
}
`
}

func testAccVPNServerConfig_openvpn_update_before() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-ovpn-upd-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name              = "tfacc-ovpn-update"
  subnet            = "10.121.0.1/24"
  radiusprofile_id  = unifi_radius_profile.test.id

  openvpn = {
    port              = 1194
    encryption_cipher = "AES_256_CBC"
  }
}
`
}

func testAccVPNServerConfig_openvpn_update_after() string {
	return `
resource "unifi_radius_profile" "test" {
  name = "tfacc-ovpn-upd-radius"

  auth_server {
    ip       = "192.168.1.100"
    port     = 1812
    secret   = "radius-secret"
  }
}

resource "unifi_vpn_server" "test" {
  name              = "tfacc-ovpn-update-renamed"
  subnet            = "10.121.0.1/24"
  radiusprofile_id  = unifi_radius_profile.test.id

  openvpn = {
    port              = 1195
    encryption_cipher = "AES_256_CBC"
  }
}
`
}

func testAccVPNServerConfig_wireguard_custom_wan() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-wan"
  subnet = "10.105.0.1/24"

  wan = {
    interface = "wan2"
  }

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
  }
}
`
}

// TestGenerateWireGuardPrivateKey verifies the provider generates a valid
// base64 32-byte Curve25519 private key when the user omits one.
func TestGenerateWireGuardPrivateKey(t *testing.T) {
	k1, err := generateWireGuardPrivateKey()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(k1)
	if err != nil {
		t.Fatalf("key is not valid base64: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("key length = %d bytes, want 32", len(raw))
	}
	// Curve25519 clamping must be applied.
	if raw[0]&7 != 0 || raw[31]&128 != 0 || raw[31]&64 == 0 {
		t.Errorf("key is not WireGuard-clamped: %x", raw)
	}
	// Keys must be unique per call.
	k2, _ := generateWireGuardPrivateKey()
	if k1 == k2 {
		t.Error("two generated keys are identical")
	}
}

func TestNewVPNServerResource(t *testing.T) {
	r := NewVPNServerResource()
	if r == nil {
		t.Fatal("NewVPNServerResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
}

func TestNewVPNServerListResource(t *testing.T) {
	r := NewVPNServerListResource()
	if r == nil {
		t.Fatal("NewVPNServerListResource() returned nil")
	}
}

func Test_vpnServerDNSModel_AttributeTypes(t *testing.T) {
	m := vpnServerDNSModel{}
	got := m.AttributeTypes()
	for _, key := range []string{"enabled", "servers"} {
		if _, ok := got[key]; !ok {
			t.Errorf("AttributeTypes() missing key %q", key)
		}
	}
	if got["enabled"] != types.BoolType {
		t.Errorf("enabled type = %v, want BoolType", got["enabled"])
	}
}

func Test_vpnServerWANModel_AttributeTypes(t *testing.T) {
	m := vpnServerWANModel{}
	got := m.AttributeTypes()
	for _, key := range []string{"ip", "interface"} {
		if _, ok := got[key]; !ok {
			t.Errorf("AttributeTypes() missing key %q", key)
		}
	}
}

func Test_vpnServerWireguardModel_AttributeTypes(t *testing.T) {
	m := vpnServerWireguardModel{}
	got := m.AttributeTypes()
	for _, key := range []string{"private_key", "public_key", "port"} {
		if _, ok := got[key]; !ok {
			t.Errorf("AttributeTypes() missing key %q", key)
		}
	}
	if got["port"] != types.Int64Type {
		t.Errorf("port type = %v, want Int64Type", got["port"])
	}
}

func Test_vpnServerL2TPModel_AttributeTypes(t *testing.T) {
	m := vpnServerL2TPModel{}
	got := m.AttributeTypes()
	for _, key := range []string{"allow_weak_ciphers", "pre_shared_key"} {
		if _, ok := got[key]; !ok {
			t.Errorf("AttributeTypes() missing key %q", key)
		}
	}
}

func Test_vpnServerOpenVPNModel_AttributeTypes(t *testing.T) {
	m := vpnServerOpenVPNModel{}
	got := m.AttributeTypes()
	for _, key := range []string{"port", "mode", "encryption_cipher", "server_crt", "server_key", "dh_key", "ca_crt", "ca_key"} {
		if _, ok := got[key]; !ok {
			t.Errorf("AttributeTypes() missing key %q", key)
		}
	}
}

func Test_vpnServerResource_IdentitySchema(t *testing.T) {
	r := newVPNServerKitResource()
	resp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(context.Background(), fwresource.IdentitySchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Errorf("IdentitySchema() produced errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.IdentitySchema.Attributes["id"]; !ok {
		t.Error("IdentitySchema missing 'id' attribute")
	}
}

func Test_vpnServerResource_networkToModel(t *testing.T) {
	ctx := context.Background()

	t.Run("wireguard network populates wireguard block", func(t *testing.T) {
		spec := vpnServerKitSpec()
		vpnType := "wireguard-server"
		name := "wg-test"
		subnet := "10.100.0.1/24"
		port := int64(51820)
		privKey := "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
		network := &unifi.Network{
			ID:                  "net-123",
			Name:                &name,
			Enabled:             true,
			IPSubnet:            &subnet,
			VPNType:             &vpnType,
			WireguardPrivateKey: &privKey,
			LocalPort:           &port,
		}
		var model vpnServerKitModel
		diags := spec.ToModel(ctx, network, &model, "default")
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "net-123" {
			t.Errorf("ID = %q, want net-123", model.ID.ValueString())
		}
		if model.Name.ValueString() != "wg-test" {
			t.Errorf("Name = %q, want wg-test", model.Name.ValueString())
		}
		if !model.Enabled.ValueBool() {
			t.Error("Enabled should be true")
		}
		if model.Wireguard.IsNull() {
			t.Fatal("Wireguard block should not be null")
		}
		var wg vpnServerWireguardModel
		if d := model.Wireguard.As(
			ctx,
			&wg,
			struct{ UnhandledNullAsEmpty, UnhandledUnknownAsEmpty bool }{},
		); d.HasError() {
			t.Fatalf("reading wireguard: %v", d)
		}
		if wg.PrivateKey.ValueString() != privKey {
			t.Errorf("PrivateKey = %q, want %q", wg.PrivateKey.ValueString(), privKey)
		}
		if wg.Port.ValueInt64() != port {
			t.Errorf("Port = %d, want %d", wg.Port.ValueInt64(), port)
		}
		// L2TP and Openvpn should be null for a wireguard server
		if !model.L2TP.IsNull() {
			t.Error("L2TP should be null for wireguard server")
		}
		if !model.Openvpn.IsNull() {
			t.Error("Openvpn should be null for wireguard server")
		}
	})
}

func Test_vpnServerResource_ListResourceConfigSchema(t *testing.T) {
	r := newVPNServerKitResource()
	resp := &fwlist.ListResourceSchemaResponse{}
	r.ListResourceConfigSchema(context.Background(), fwlist.ListResourceSchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Errorf("ListResourceConfigSchema() produced errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.Schema.Attributes["site"]; !ok {
		t.Error("ListResourceConfigSchema missing 'site' attribute")
	}
}

func Test_generateWireGuardPrivateKey(t *testing.T) {
	got, err := generateWireGuardPrivateKey()
	if err != nil {
		t.Fatalf("generateWireGuardPrivateKey() error = %v", err)
	}
	if got == "" {
		t.Error("generateWireGuardPrivateKey() returned empty string")
	}
	raw, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("result is not valid base64: %v", err)
	}
	if len(raw) != 32 {
		t.Errorf("key length = %d bytes, want 32", len(raw))
	}
}

func TestAccVPNServerList_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccVPNServerConfig_wireguard_basic(),
			},
			{
				Query: true,
				Config: `
					provider "unifi" {}
					list "unifi_vpn_server" "test" {
						provider = unifi
						config {
							filter {
								name  = "name"
								value = "tfacc-wg-server"
						  }
					  }
					}
				`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast("unifi_vpn_server.test", 1),
				},
			},
		},
	})
}

// TestVPNServerDNSServersFromNetworkReadsBackEmptyNotNullWhenConfigured pins
// the read-side half of "an explicit list, even an empty one, is
// authoritative": a controller reporting all four slots empty reads back as
// an empty, non-null list when the prior config named dns.servers at all
// (even as []), and as null when it never did. Without this, `servers = []`
// clears every slot (measured live) but state comes back null; since
// dns.servers is Optional, not Computed, the next plan disagrees with state
// forever.
func TestVPNServerDNSServersFromNetworkReadsBackEmptyNotNullWhenConfigured(t *testing.T) {
	ctx := context.Background()
	network := &unifi.Network{} // every slot nil: the controller reports none.

	emptyServers, d := types.ListValueFrom(ctx, types.StringType, []string{})
	if d.HasError() {
		t.Fatalf("building an empty servers list: %v", d)
	}

	t.Run("prior servers was an explicit empty list", func(t *testing.T) {
		prior, d := types.ObjectValueFrom(ctx, vpnServerDNSModel{}.AttributeTypes(), vpnServerDNSModel{
			Enabled: types.BoolValue(true),
			Servers: emptyServers,
		})
		if d.HasError() {
			t.Fatalf("building prior: %v", d)
		}

		var diags diag.Diagnostics
		got := vpnServerDNSServersFromNetwork(ctx, &diags, network, vpnServerDNSServersTouched(prior))
		if diags.HasError() {
			t.Fatalf("decoding: %v", diags)
		}
		if got.IsNull() {
			t.Error("servers = null, want a non-null empty list")
		}
		if len(got.Elements()) != 0 {
			t.Errorf("servers has %d elements, want 0", len(got.Elements()))
		}
	})

	t.Run("prior servers was never configured", func(t *testing.T) {
		prior := types.ObjectNull(vpnServerDNSModel{}.AttributeTypes())

		var diags diag.Diagnostics
		got := vpnServerDNSServersFromNetwork(ctx, &diags, network, vpnServerDNSServersTouched(prior))
		if diags.HasError() {
			t.Fatalf("decoding: %v", diags)
		}
		if !got.IsNull() {
			t.Errorf("servers = %v, want null", got)
		}
	})
}

// TestVPNServerDNSServersRejectsAFifthServerAtPlan pins the
// listvalidator.SizeAtMost(4) added alongside the four-slot lift: the
// controller carries exactly four dhcpd_dns_N slots, so a fifth server
// belongs in a plan-time error, not a silent truncation.
func TestVPNServerDNSServersRejectsAFifthServerAtPlan(t *testing.T) {
	ctx := context.Background()
	var response fwresource.SchemaResponse
	newVPNServerKitResource().Schema(ctx, fwresource.SchemaRequest{}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("build the schema: %v", response.Diagnostics)
	}

	dnsAttr, ok := response.Schema.Attributes["dns"]
	if !ok {
		t.Fatal(`schema is missing attribute "dns"`)
	}
	dnsNested, ok := dnsAttr.(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf(`attribute "dns" is a %T, want schema.SingleNestedAttribute`, dnsAttr)
	}
	serversAttr, ok := dnsNested.Attributes["servers"]
	if !ok {
		t.Fatal(`dns is missing member "servers"`)
	}
	listAttr, ok := serversAttr.(schema.ListAttribute)
	if !ok {
		t.Fatalf(`dns.servers is a %T, want schema.ListAttribute`, serversAttr)
	}

	validateServers := func(t *testing.T, servers []string) diag.Diagnostics {
		t.Helper()
		list, d := types.ListValueFrom(ctx, types.StringType, servers)
		if d.HasError() {
			t.Fatalf("building the list value: %v", d)
		}
		var diags diag.Diagnostics
		for _, v := range listAttr.Validators {
			validateResp := &validator.ListResponse{}
			v.ValidateList(ctx, validator.ListRequest{
				Path:        path.Root("dns").AtName("servers"),
				ConfigValue: list,
			}, validateResp)
			diags.Append(validateResp.Diagnostics...)
		}
		return diags
	}

	if diags := validateServers(t, []string{
		"1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4", "5.5.5.5",
	}); !diags.HasError() {
		t.Error("five servers passed config validation; want a plan-time error, since " +
			"the controller has only four dhcpd_dns_N slots to hold them")
	}
	// The control: four, the declared maximum, must still pass.
	if diags := validateServers(t, []string{
		"1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4",
	}); diags.HasError() {
		t.Errorf("four servers failed config validation: %v", diags)
	}
}

// A shorter list empties the slots it no longer reaches, and so does removing
// the list. A slot nothing filled is not mentioned.
func TestVPNServerDNSAcrossPriorAndPlanShapes(t *testing.T) {
	with := func(servers ...string) *vpnServerKitModel {
		list := types.ListNull(types.StringType)
		if servers != nil {
			list = types.ListValueMust(types.StringType, nil)
			for _, server := range servers {
				list = types.ListValueMust(types.StringType, append(list.Elements(), types.StringValue(server)))
			}
		}
		return &vpnServerKitModel{
			Wireguard: nullObject(t, vpnServerWireguardModel{}.AttributeTypes(), nil),
			DNS: types.ObjectValueMust(vpnServerDNSModel{}.AttributeTypes(), map[string]attr.Value{
				"enabled": types.BoolValue(true), "servers": list,
			}),
		}
	}
	none := with()
	none.DNS = types.ObjectNull(vpnServerDNSModel{}.AttributeTypes())
	for name, test := range map[string]struct {
		prior, plan *vpnServerKitModel
		want        [4]any
	}{
		"three to one":    {with("1.1.1.1", "2.2.2.2", "3.3.3.3"), with("1.1.1.1"), [4]any{"1.1.1.1", "", "", nil}},
		"list removed":    {with("1.1.1.1", "2.2.2.2", "3.3.3.3"), with(), [4]any{"", "", "", nil}},
		"list emptied":    {with("1.1.1.1", "2.2.2.2", "3.3.3.3"), with([]string{}...), [4]any{"", "", "", nil}},
		"one to three":    {with("1.1.1.1"), with("1.1.1.1", "2.2.2.2", "3.3.3.3"), [4]any{"1.1.1.1", "2.2.2.2", "3.3.3.3", nil}},
		"four to two":     {with("1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4"), with("1.1.1.1", "9.9.9.9"), [4]any{"1.1.1.1", "9.9.9.9", "", ""}},
		"no block before": {none, with("1.1.1.1"), [4]any{"1.1.1.1", nil, nil, nil}},
	} {
		body, diags := vpnServerKitSpec().PatchBody(t.Context(), test.plan, test.prior)
		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}
		if got := [4]any{body["dhcpd_dns_1"], body["dhcpd_dns_2"], body["dhcpd_dns_3"], body["dhcpd_dns_4"]}; got != test.want {
			t.Errorf("%s: sent %v, want %v", name, got, test.want)
		}
	}
}

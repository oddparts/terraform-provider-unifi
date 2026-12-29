package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	fwlist "github.com/hashicorp/terraform-plugin-framework/list"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

func TestAccWireguardPeer_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWireguardPeerConfig_basic(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"name",
						"tfacc-wg-peer",
					),
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"interface_ip",
						"192.0.2.10",
					),
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"public_key",
						"ZmFrZS10ZXN0LXdpcmVndWFyZC1wdWJrZXkAAAAAAAA=",
					),
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"allowed_ips.#",
						"0",
					),
					resource.TestCheckResourceAttrSet("unifi_wireguard_peer.test", "id"),
					resource.TestCheckResourceAttrPair(
						"unifi_wireguard_peer.test",
						"network_id",
						"unifi_vpn_server.test",
						"id",
					),
				),
			},
			{
				ResourceName:      "unifi_wireguard_peer.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["unifi_wireguard_peer.test"]
					if !ok {
						return "", fmt.Errorf("resource not found in state")
					}
					return rs.Primary.Attributes["network_id"] + ":" + rs.Primary.ID, nil
				},
			},
		},
	})
}

func TestAccWireguardPeer_update(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWireguardPeerConfig_basic(),
				Check: resource.TestCheckResourceAttr(
					"unifi_wireguard_peer.test",
					"interface_ip",
					"192.0.2.10",
				),
			},
			{
				Config: testAccWireguardPeerConfig_update(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"interface_ip",
						"192.0.2.20",
					),
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"allowed_ips.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_wireguard_peer.test",
						"allowed_ips.0",
						"198.51.100.0/24",
					),
				),
			},
		},
	})
}

// A peer created with a pre-shared key keeps it through an update that does
// not touch the key, and through one whose configuration drops it: the key is
// Optional+Computed and left out of a write that does not name it.
func TestAccWireguardPeer_presharedKey(t *testing.T) {
	const psk = "dGZhY2Mtd2lyZWd1YXJkLXByZXNoYXJlZC1rZXktMzI="
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccWireguardPeerConfig_presharedKey("192.0.2.10", true),
				Check: resource.TestCheckResourceAttr(
					"unifi_wireguard_peer.test", "preshared_key", psk),
			},
			{
				Config: testAccWireguardPeerConfig_presharedKey("192.0.2.20", true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_wireguard_peer.test", "interface_ip", "192.0.2.20"),
					resource.TestCheckResourceAttr("unifi_wireguard_peer.test", "preshared_key", psk),
				),
			},
			{
				Config: testAccWireguardPeerConfig_presharedKey("192.0.2.30", false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_wireguard_peer.test", "interface_ip", "192.0.2.30"),
					resource.TestCheckResourceAttr("unifi_wireguard_peer.test", "preshared_key", psk),
				),
			},
		},
	})
}

func testAccWireguardPeerConfig_presharedKey(interfaceIP string, withKey bool) string {
	key := ""
	if withKey {
		key = `preshared_key = "dGZhY2Mtd2lyZWd1YXJkLXByZXNoYXJlZC1rZXktMzI="`
	}
	return fmt.Sprintf(`
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-peer-server"
  subnet = "192.0.2.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51822
  }
}

resource "unifi_wireguard_peer" "test" {
  network_id   = unifi_vpn_server.test.id
  name         = "tfacc-wg-peer"
  interface_ip = %q
  public_key   = "ZmFrZS10ZXN0LXdpcmVndWFyZC1wdWJrZXkAAAAAAAA="
  %s
}
`, interfaceIP, key)
}

func testAccWireguardPeerConfig_basic() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-peer-server"
  subnet = "192.0.2.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51822
  }
}

resource "unifi_wireguard_peer" "test" {
  network_id   = unifi_vpn_server.test.id
  name         = "tfacc-wg-peer"
  interface_ip = "192.0.2.10"
  public_key   = "ZmFrZS10ZXN0LXdpcmVndWFyZC1wdWJrZXkAAAAAAAA="
}
`
}

func testAccWireguardPeerConfig_update() string {
	return `
resource "unifi_vpn_server" "test" {
  name   = "tfacc-wg-peer-server"
  subnet = "192.0.2.1/24"

  wireguard = {
    private_key = "WPiBa/Ak1W+8Sp8L5yvbyhHeRO2o5kJvihq2VtJ+kFg="
    port        = 51822
  }
}

resource "unifi_wireguard_peer" "test" {
  network_id   = unifi_vpn_server.test.id
  name         = "tfacc-wg-peer"
  interface_ip = "192.0.2.20"
  public_key   = "ZmFrZS10ZXN0LXdpcmVndWFyZC1wdWJrZXkAAAAAAAA="
  allowed_ips  = ["198.51.100.0/24"]
}
`
}

func TestNewWireguardPeerResource(t *testing.T) {
	r := NewWireguardPeerResource()
	if r == nil {
		t.Fatal("NewWireguardPeerResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
	if _, ok := r.(fwresource.ResourceWithIdentity); !ok {
		t.Error("expected ResourceWithIdentity interface")
	}
}

func TestNewWireguardPeerListResource(t *testing.T) {
	r := NewWireguardPeerListResource()
	if r == nil {
		t.Fatal("NewWireguardPeerListResource() returned nil")
	}
	if _, ok := r.(fwlist.ListResourceWithConfigure); !ok {
		t.Error("expected fwlist.ListResourceWithConfigure interface")
	}
}

func Test_wireguardPeerResource_IdentitySchema(t *testing.T) {
	r := newWireguardPeerKitResource()
	resp := &fwresource.IdentitySchemaResponse{}
	r.IdentitySchema(context.Background(), fwresource.IdentitySchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("IdentitySchema() returned errors: %v", resp.Diagnostics)
	}
	if len(resp.IdentitySchema.Attributes) == 0 {
		t.Error("IdentitySchema() returned no attributes")
	}
	if _, ok := resp.IdentitySchema.Attributes["id"]; !ok {
		t.Error("IdentitySchema() missing 'id' attribute")
	}
}

func Test_wireguardPeer_ToSDK(t *testing.T) {
	ctx := context.Background()
	spec := wireguardPeerKitSpec()

	t.Run("maps all fields", func(t *testing.T) {
		allowedIPs, _ := types.ListValueFrom(
			ctx,
			types.StringType,
			[]string{"10.0.0.0/8", "192.168.1.0/24"},
		)
		model := &wireguardPeerKitModel{
			Name:        types.StringValue("my-peer"),
			InterfaceIP: types.StringValue("10.0.0.2"),
			PublicKey:   types.StringValue("abc123=="),
			AllowedIPs:  allowedIPs,
		}
		got, diags := spec.ToSDK(ctx, model)
		if diags.HasError() {
			t.Fatalf("ToSDK() errors: %v", diags)
		}
		if got == nil {
			t.Fatal("ToSDK() returned nil")
		}
		if util.OrZero(got.Name) != "my-peer" {
			t.Errorf("Name = %q, want my-peer", util.OrZero(got.Name))
		}
		if util.OrZero(got.InterfaceIP) != "10.0.0.2" {
			t.Errorf("InterfaceIP = %q, want 10.0.0.2", util.OrZero(got.InterfaceIP))
		}
		if util.OrZero(got.PublicKey) != "abc123==" {
			t.Errorf("PublicKey = %q, want abc123==", util.OrZero(got.PublicKey))
		}
		if len(got.AllowedIPs) != 2 {
			t.Errorf("AllowedIPs len = %d, want 2", len(got.AllowedIPs))
		}
	})

	t.Run("null allowed_ips gives empty slice", func(t *testing.T) {
		model := &wireguardPeerKitModel{
			Name:        types.StringValue("peer2"),
			InterfaceIP: types.StringValue("10.0.0.3"),
			PublicKey:   types.StringValue("xyz=="),
			AllowedIPs:  types.ListNull(types.StringType),
		}
		got, diags := spec.ToSDK(ctx, model)
		if diags.HasError() {
			t.Fatalf("ToSDK() errors: %v", diags)
		}
		if got.AllowedIPs == nil {
			t.Error("AllowedIPs should be non-nil empty slice, got nil")
		}
		if len(got.AllowedIPs) != 0 {
			t.Errorf("AllowedIPs should be empty, got %v", got.AllowedIPs)
		}
	})
}

func Test_wireguardPeer_ToModel(t *testing.T) {
	ctx := context.Background()
	spec := wireguardPeerKitSpec()

	t.Run("populates all model fields", func(t *testing.T) {
		peer := &unifi.WireGuardPeer{
			ID:          "peer-abc",
			NetworkID:   new("net-xyz"),
			Name:        new("my-peer"),
			InterfaceIP: new("10.0.0.5"),
			PublicKey:   new("pubkey=="),
			AllowedIPs:  []string{"172.16.0.0/12"},
		}
		var model wireguardPeerKitModel
		diags := spec.ToModel(ctx, peer, &model, "default")
		if diags.HasError() {
			t.Fatalf("ToModel() errors: %v", diags)
		}
		if model.ID.ValueString() != "peer-abc" {
			t.Errorf("ID = %q, want peer-abc", model.ID.ValueString())
		}
		if model.Site.ValueString() != "default" {
			t.Errorf("Site = %q, want default", model.Site.ValueString())
		}
		if model.NetworkID.ValueString() != "net-xyz" {
			t.Errorf("NetworkID = %q, want net-xyz", model.NetworkID.ValueString())
		}
		if model.Name.ValueString() != "my-peer" {
			t.Errorf("Name = %q, want my-peer", model.Name.ValueString())
		}
		if model.InterfaceIP.ValueString() != "10.0.0.5" {
			t.Errorf("InterfaceIP = %q, want 10.0.0.5", model.InterfaceIP.ValueString())
		}
		if model.PublicKey.ValueString() != "pubkey==" {
			t.Errorf("PublicKey = %q, want pubkey==", model.PublicKey.ValueString())
		}
		if len(model.AllowedIPs.Elements()) != 1 {
			t.Errorf("AllowedIPs len = %d, want 1", len(model.AllowedIPs.Elements()))
		}
	})

	t.Run("empty allowed_ips becomes empty list", func(t *testing.T) {
		peer := &unifi.WireGuardPeer{
			ID:          "peer-empty",
			NetworkID:   new("net-1"),
			Name:        new("p"),
			InterfaceIP: new("10.0.0.1"),
			PublicKey:   new("k=="),
			AllowedIPs:  []string{},
		}
		var model wireguardPeerKitModel
		diags := spec.ToModel(ctx, peer, &model, "site1")
		if diags.HasError() {
			t.Fatalf("ToModel() errors: %v", diags)
		}
		if model.AllowedIPs.IsNull() {
			t.Error("AllowedIPs should not be null for empty slice")
		}
		if len(model.AllowedIPs.Elements()) != 0 {
			t.Errorf(
				"AllowedIPs should be empty, got %d elements",
				len(model.AllowedIPs.Elements()),
			)
		}
	})
}

func Test_wireguardPeerResource_ListResourceConfigSchema(t *testing.T) {
	r := newWireguardPeerKitResource()
	resp := &fwlist.ListResourceSchemaResponse{}
	r.ListResourceConfigSchema(context.Background(), fwlist.ListResourceSchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("ListResourceConfigSchema() returned errors: %v", resp.Diagnostics)
	}
	if _, ok := resp.Schema.Attributes["site"]; !ok {
		t.Error("ListResourceConfigSchema() missing 'site' attribute")
	}
	if _, ok := resp.Schema.Attributes["network_id"]; !ok {
		t.Error("ListResourceConfigSchema() missing 'network_id' attribute")
	}
}

// lazyStringVariable implements config.Variable, reading a *string at JSON
// marshal time, so a query step can reference a value (e.g. a resource ID)
// captured by an earlier step but not yet known when the steps are built.
type lazyStringVariable struct {
	value *string
}

func (v lazyStringVariable) MarshalJSON() ([]byte, error) {
	return json.Marshal(*v.value)
}

func TestAccWireguardPeerList_basic(t *testing.T) {
	var serverID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccWireguardPeerConfig_basic(),
				Check:  testAccCaptureResourceID("unifi_vpn_server.test", &serverID),
			},
			{
				// Query steps only honor the inline Config field;
				// ConfigFile/ConfigDirectory are ignored by the query runner,
				// so network_id is injected via ConfigVariables instead.
				Query: true,
				Config: `
provider "unifi" {}

variable "network_id" {
  type = string
}

list "unifi_wireguard_peer" "test" {
  provider = unifi
  config {
    network_id = var.network_id
    filter {
      name  = "name"
      value = "tfacc-wg-peer"
    }
  }
}
`,
				ConfigVariables: config.Variables{
					"network_id": lazyStringVariable{value: &serverID},
				},
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast("unifi_wireguard_peer.test", 1),
				},
			},
		},
	})
}

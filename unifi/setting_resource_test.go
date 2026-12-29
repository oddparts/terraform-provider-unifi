package unifi

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/controllertest"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

func TestAccSettingResource_mgmt(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_mgmt(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.auto_upgrade",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_enabled",
						"false",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"mgmt.%",
					"mgmt.auto_upgrade",
					"mgmt.ssh_enabled",
				},
			},
		},
	})
}

// TestAccSettingResource_mgmtMaskedWriteLeavesSiblingsAlone is R2-B part 1's
// spike gate: mgmt is served through resourcekit.SpecSection, whose Write
// sends UpdateSettingFields with a mask naming only the fields the plan
// set. led_enabled is never named -- the config here never mentions it --
// so setting it out of band, then applying a config change to a DIFFERENT
// mgmt attribute, must leave it alone. Before the spike, writeMgmtSection's
// read-modify-write would have carried whatever it fetched (a fetch that
// races the out-of-band write): either way this pins the new mechanism, not
// a coincidence of timing.
func TestAccSettingResource_mgmtMaskedWriteLeavesSiblingsAlone(t *testing.T) {
	const ledOutOfBand = true

	setLedEnabledOutOfBand := func() {
		client, site := probeClient(t)
		ctx := context.Background()
		_, mgmt, err := ui.GetSetting[*settings.Mgmt](client, ctx, site)
		if err != nil {
			t.Fatalf("reading mgmt out of band: %v", err)
		}
		mgmt.LedEnabled = ledOutOfBand
		if err := client.UpdateSetting(ctx, site, mgmt); err != nil {
			t.Fatalf("setting led_enabled out of band: %v", err)
		}
		_, back, err := ui.GetSetting[*settings.Mgmt](client, ctx, site)
		if err != nil {
			t.Fatalf("reading mgmt back out of band: %v", err)
		}
		if back.LedEnabled != ledOutOfBand {
			t.Fatalf("the controller did not store led_enabled=%v (got %v), so there is "+
				"nothing for the next apply to clobber and this test would pass vacuously",
				ledOutOfBand, back.LedEnabled)
		}
		t.Logf("POSITIVE CONTROL: controller holds led_enabled=%v before the apply "+
			"that changes a different mgmt attribute", back.LedEnabled)
	}

	checkLedSurvived := func(*terraform.State) error {
		client, site := probeClient(t)
		_, mgmt, err := ui.GetSetting[*settings.Mgmt](client, context.Background(), site)
		if err != nil {
			return err
		}
		if mgmt.LedEnabled != ledOutOfBand {
			return fmt.Errorf(
				"led_enabled = %v after an apply that only changed auto_upgrade; the "+
					"masked write named auto_upgrade alone and must not have touched this",
				mgmt.LedEnabled)
		}
		t.Logf("led_enabled survived the masked write as %v", mgmt.LedEnabled)
		return nil
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "unifi_setting" "test" {
  mgmt = {
    ssh_enabled = true
  }
}
`,
			},
			{
				PreConfig: setLedEnabledOutOfBand,
				Config: `
resource "unifi_setting" "test" {
  mgmt = {
    ssh_enabled  = true
    auto_upgrade = true
  }
}
`,
				Check: checkLedSurvived,
			},
		},
	})
}

func TestAccSettingResource_radius(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_radius(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radius.accounting_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radius.auth_port",
						"1812",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radius.acct_port",
						"1813",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					// SpecSection.Read only fetches a section when Configured(plan)
					// is true; import's state has just id set, so radius reads
					// back null instead of the applied values.
					"radius.secret", // Secret is sensitive and won't be in state after import
					"radius.%",
					"radius.accounting_enabled",
					"radius.enabled",
					"radius.acct_port",
					"radius.auth_port",
					"radius.interim_update_interval",
				},
			},
		},
	})
}

func TestAccSettingResource_usg(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_usg(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"usg.ftp_module",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"usg.%",
					"usg.ftp_module",
				},
			},
		},
	})
}

func TestAccSettingResource_combined(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_combined(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.auto_upgrade",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radius.accounting_enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"usg.ftp_module",
						"false",
					),
				),
			},
			{
				Config: testAccSettingConfig_combinedUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.auto_upgrade",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radius.accounting_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"usg.ftp_module",
						"true",
					),
				),
			},
		},
	})
}

func TestAccSettingResource_sshKeys(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_sshKeys(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_enabled",
						"true",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "mgmt.ssh_keys.#", "1"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_keys.0.name",
						"test-key",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_keys.0.type",
						"ssh-rsa",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_keys.0.comment",
						"Test SSH Key",
					),
				),
			},
			{
				Config: testAccSettingConfig_sshKeysUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_setting.test", "mgmt.ssh_keys.#", "2"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_keys.0.name",
						"test-key",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mgmt.ssh_keys.1.name",
						"test-key-2",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_mgmt() string {
	return `
resource "unifi_setting" "test" {
  mgmt = {
    auto_upgrade = true
    ssh_enabled  = false
  }
}
`
}

func testAccSettingConfig_radius() string {
	return `
resource "unifi_setting" "test" {
  radius = {
    accounting_enabled = true
    auth_port          = 1812
    acct_port          = 1813
    secret             = "test-secret-123"
  }
}
`
}

func testAccSettingConfig_usg() string {
	return `
resource "unifi_setting" "test" {
  usg = {
    ftp_module = true
  }
}
`
}

func testAccSettingConfig_combined() string {
	return `
resource "unifi_setting" "test" {
  mgmt = {
    auto_upgrade = true
    ssh_enabled  = true
  }

  radius = {
    accounting_enabled = false
  }

  usg = {
    ftp_module = false
  }
}
`
}

func testAccSettingConfig_combinedUpdate() string {
	return `
resource "unifi_setting" "test" {
  mgmt = {
    auto_upgrade = false
    ssh_enabled  = false
  }

  radius = {
    accounting_enabled = true
  }

  usg = {
    ftp_module = true
  }
}
`
}

func testAccSettingConfig_sshKeys() string {
	return `
resource "unifi_setting" "test" {
  mgmt = {
    ssh_enabled = true
    ssh_keys = [{
      name    = "test-key"
      type    = "ssh-rsa"
      key     = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDTest123"
      comment = "Test SSH Key"
    }]
  }
}
`
}

func TestAccSettingResource_doh(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_dohAuto(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.state",
						"auto",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"doh.%",
					"doh.state",
				},
			},
			{
				Config: testAccSettingConfig_dohOff(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.state",
						"off",
					),
				),
			},
		},
	})
}

func TestAccSettingResource_dohCustomServers(t *testing.T) {
	// custom_servers requires controller support beyond simulation/demo mode:
	// the simulation controller returns DohCustomServersUnsupported (400).
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("custom DoH servers require a real controller; set UNIFI_SKIP_CONTAINER to run")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_dohCustomServers(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.state",
						"custom",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.custom_servers.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.custom_servers.0.server_name",
						"my-resolver",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"doh.custom_servers.0.enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"doh.%",
					"doh.state",
					"doh.custom_servers.#",
					"doh.custom_servers.0.server_name",
					"doh.custom_servers.0.sdns_stamp",
					"doh.custom_servers.0.enabled",
				},
			},
		},
	})
}

func TestAccSettingResource_ips(t *testing.T) {
	// ips_mode ids/ips/ipsInline requires a real UniFi gateway (UDM/USG); the
	// simulation controller accepts the PUT but reverts ips_mode to
	// "disabled" on read-back.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_ips(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.ips_mode",
						"disabled",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.restrict_torrents",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"ips.%",
					"ips.ips_mode",
					"ips.restrict_torrents",
				},
			},
			{
				Config: testAccSettingConfig_ipsDisabled(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.ips_mode",
						"disabled",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.restrict_torrents",
						"false",
					),
				),
			},
		},
	})
}

func TestAccSettingResource_ipsHoneypot(t *testing.T) {
	// Honeypot requires a UDM-class gateway; the simulation controller
	// presents as a USG, which returns HoneypotIsNotSupportedInUsg (400).
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("honeypot requires a real UDM-class controller; set UNIFI_SKIP_CONTAINER to run")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_ipsHoneypot(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.honeypot_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.honeypot.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.honeypot.0.ip_address",
						"10.1.10.254",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ips.honeypot.0.version",
						"v4",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_dohAuto() string {
	return `
resource "unifi_setting" "test" {
  doh = {
    state = "auto"
  }
}
`
}

func testAccSettingConfig_dohOff() string {
	return `
resource "unifi_setting" "test" {
  doh = {
    state = "off"
  }
}
`
}

func testAccSettingConfig_dohCustomServers() string {
	return `
resource "unifi_setting" "test" {
  doh = {
    state = "custom"
    custom_servers = [{
      server_name = "my-resolver"
      sdns_stamp  = "sdns://AgcAAAAAAAAACTEyNy4wLjAuMQA"
      enabled     = true
    }]
  }
}
`
}

func testAccSettingConfig_ips() string {
	return `
resource "unifi_setting" "test" {
  ips = {
    ips_mode          = "disabled"
    restrict_torrents = true
  }
}
`
}

func testAccSettingConfig_ipsDisabled() string {
	return `
resource "unifi_setting" "test" {
  ips = {
    ips_mode          = "disabled"
    restrict_torrents = false
  }
}
`
}

func testAccSettingConfig_ipsHoneypot() string {
	return `
resource "unifi_network" "test" {
  name   = "test-honeypot-network"
  subnet = "10.1.10.1/24"
  vlan   = 10
}

resource "unifi_setting" "test" {
  ips = {
    honeypot_enabled = true
    honeypot = [{
      ip_address = "10.1.10.254"
      network_id = unifi_network.test.id
      version    = "v4"
    }]
  }
}
`
}

func testAccSettingConfig_sshKeysUpdate() string {
	return `
resource "unifi_setting" "test" {
  mgmt = {
    ssh_enabled = true
    ssh_keys = [
      {
        name    = "test-key"
        type    = "ssh-rsa"
        key     = "ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQDTest123"
        comment = "Test SSH Key"
      },
      {
        name    = "test-key-2"
        type    = "ssh-ed25519"
        key     = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITest456"
        comment = "Second Test Key"
      }
    ]
  }
}
`
}

// TestAccSettingResource_autoSpeedtest, _country, _dpi, _lcm,
// _networkOptimization, _ntp, _syslog and _igmpSnooping are the RED/GREEN
// net for the R2-B part 2 migration: these eight sections had zero live
// coverage before this test, so their move to the resource kit would
// otherwise be judged by unit round-trips alone. Proved green against the
// legacy code first; a future regression in the migrated section fails one
// of these instead of shipping silently.

func TestAccSettingResource_autoSpeedtest(t *testing.T) {
	// auto_speedtest requires a real WAN uplink: the simulation controller has
	// none, so it answers api.err.SpeedTestNotSupported (400) on the write.
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("auto speedtest requires a real controller with a WAN uplink; set UNIFI_SKIP_CONTAINER to run")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_autoSpeedtest(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"auto_speedtest.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"auto_speedtest.cron_expr",
						"0 3 * * *",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"auto_speedtest.%",
					"auto_speedtest.enabled",
					"auto_speedtest.cron_expr",
				},
			},
			{
				Config: testAccSettingConfig_autoSpeedtestUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"auto_speedtest.enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"auto_speedtest.cron_expr",
						"0 3 * * *",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_autoSpeedtest() string {
	return `
resource "unifi_setting" "test" {
  auto_speedtest = {
    enabled   = true
    cron_expr = "0 3 * * *"
  }
}
`
}

func testAccSettingConfig_autoSpeedtestUpdate() string {
	return `
resource "unifi_setting" "test" {
  auto_speedtest = {
    enabled   = false
    cron_expr = "0 3 * * *"
  }
}
`
}

func TestAccSettingResource_country(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_country(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"country.code",
						"826",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"country.%",
					"country.code",
				},
			},
			{
				Config: testAccSettingConfig_countryUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"country.code",
						"276",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_country() string {
	return `
resource "unifi_setting" "test" {
  country = {
    code = 826
  }
}
`
}

func testAccSettingConfig_countryUpdate() string {
	return `
resource "unifi_setting" "test" {
  country = {
    code = 276
  }
}
`
}

func TestAccSettingResource_dpi(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_dpi(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dpi.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dpi.fingerprinting_enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"dpi.%",
					"dpi.enabled",
					"dpi.fingerprinting_enabled",
				},
			},
			{
				Config: testAccSettingConfig_dpiUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dpi.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dpi.fingerprinting_enabled",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_dpi() string {
	return `
resource "unifi_setting" "test" {
  dpi = {
    enabled                = true
    fingerprinting_enabled = true
  }
}
`
}

func testAccSettingConfig_dpiUpdate() string {
	return `
resource "unifi_setting" "test" {
  dpi = {
    enabled                = true
    fingerprinting_enabled = false
  }
}
`
}

func TestAccSettingResource_lcm(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_lcm(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"lcm.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"lcm.brightness",
						"50",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"lcm.%",
					"lcm.brightness",
					"lcm.enabled",
					"lcm.idle_timeout",
					"lcm.sync",
					"lcm.touch_event",
				},
			},
			{
				Config: testAccSettingConfig_lcmUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"lcm.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"lcm.brightness",
						"80",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_lcm() string {
	return `
resource "unifi_setting" "test" {
  lcm = {
    enabled    = true
    brightness = 50
  }
}
`
}

func testAccSettingConfig_lcmUpdate() string {
	return `
resource "unifi_setting" "test" {
  lcm = {
    enabled    = true
    brightness = 80
  }
}
`
}

func TestAccSettingResource_networkOptimization(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_networkOptimization(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"network_optimization.enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"network_optimization.%",
					"network_optimization.enabled",
				},
			},
			{
				Config: testAccSettingConfig_networkOptimizationUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"network_optimization.enabled",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_networkOptimization() string {
	return `
resource "unifi_setting" "test" {
  network_optimization = {
    enabled = true
  }
}
`
}

func testAccSettingConfig_networkOptimizationUpdate() string {
	return `
resource "unifi_setting" "test" {
  network_optimization = {
    enabled = false
  }
}
`
}

// TestAccSettingResource_ntp asserts what the controller actually does with
// ntp_server_1, ntp_server_2 and setting_preference = "manual": a
// live-controller probe against this branch's own masked write (not the
// legacy whole-object PUT the round 1 finding ran through, whose omitempty
// tag never let an explicit "" reach the wire) found that ntp_server_2
// clears to a literal "" both when configured that way from create and when
// updated back to "" from a previously-set value. Both are asserted here as
// exact values, not merely TestCheckResourceAttrSet.
func TestAccSettingResource_ntp(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_ntp(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_1",
						"time.example.com",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.setting_preference",
						"manual",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_2",
						"",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"ntp.%",
					"ntp.ntp_server_1",
					"ntp.ntp_server_2",
					"ntp.ntp_server_3",
					"ntp.ntp_server_4",
					"ntp.setting_preference",
				},
			},
			{
				Config: testAccSettingConfig_ntpUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_1",
						"time.cloudflare.com",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_2",
						"time.probe-configured.example.com",
					),
				),
			},
			{
				Config: testAccSettingConfig_ntpUpdateCleared(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_1",
						"time.cloudflare.com",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ntp.ntp_server_2",
						"",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_ntp() string {
	return `
resource "unifi_setting" "test" {
  ntp = {
    ntp_server_1       = "time.example.com"
    ntp_server_2       = ""
    setting_preference = "manual"
  }
}
`
}

func testAccSettingConfig_ntpUpdate() string {
	return `
resource "unifi_setting" "test" {
  ntp = {
    ntp_server_1       = "time.cloudflare.com"
    ntp_server_2       = "time.probe-configured.example.com"
    setting_preference = "manual"
  }
}
`
}

func testAccSettingConfig_ntpUpdateCleared() string {
	return `
resource "unifi_setting" "test" {
  ntp = {
    ntp_server_1       = "time.cloudflare.com"
    ntp_server_2       = ""
    setting_preference = "manual"
  }
}
`
}

func TestAccSettingResource_syslog(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_syslog(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.ip",
						"10.0.0.5",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.port",
						"514",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.contents.#",
						"2",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.contents.0",
						"device",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.contents.1",
						"client",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"syslog.%",
					"syslog.contents",
					"syslog.debug",
					"syslog.enabled",
					"syslog.ip",
					"syslog.log_all_contents",
					"syslog.netconsole_enabled",
					"syslog.netconsole_host",
					"syslog.netconsole_port",
					"syslog.port",
					"syslog.this_controller",
					"syslog.this_controller_encrypted_only",
				},
			},
			{
				Config: testAccSettingConfig_syslogUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.ip",
						"10.0.0.5",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"syslog.contents.#",
						"2",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_syslog() string {
	return `
resource "unifi_setting" "test" {
  syslog = {
    enabled  = true
    ip       = "10.0.0.5"
    port     = 514
    contents = ["device", "client"]
  }
}
`
}

func testAccSettingConfig_syslogUpdate() string {
	return `
resource "unifi_setting" "test" {
  syslog = {
    enabled  = false
    ip       = "10.0.0.5"
    port     = 514
    contents = ["device", "client"]
  }
}
`
}

// TestAccSettingResource_igmpSnooping exercises the site-level
// igmp_snooping setting through enabled, and network_ids pointed at a real
// network so the round 1 finding (enabled read back false with no networks
// named) gets a fair test. querier_mode is OFF because Network 11 refuses to
// enable snooping in its default mode, PRIMARY_AND_FAILOVER, without a primary
// querier, and this test is about enabled and network_ids rather than the
// querier. OFF is accepted on 10.6 too, so both releases run the same steps.
// The flood attributes are left to the controller.
func TestAccSettingResource_igmpSnooping(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_igmpSnooping(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"igmp_snooping.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"igmp_snooping.network_ids.#",
						"1",
					),
					resource.TestCheckResourceAttrPair(
						"unifi_setting.test", "igmp_snooping.network_ids.0",
						"unifi_network.test", "id",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "igmp_snooping.querier_mode", "OFF",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// Import leaves every section null (see settingResource's
				// ImportState), so verify skips the section and the check
				// asserts it is null instead.
				ImportStateVerifyIgnore: []string{"igmp_snooping."},
				ImportStateCheck:        checkImportedSectionNull("igmp_snooping"),
			},
			{
				Config: testAccSettingConfig_igmpSnoopingUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"igmp_snooping.enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"igmp_snooping.network_ids.#",
						"1",
					),
				),
			},
		},
	})
}

// checkImportedSectionNull asserts the imported unifi_setting carries no
// attribute under section.
func checkImportedSectionNull(section string) resource.ImportStateCheckFunc {
	return func(states []*terraform.InstanceState) error {
		if len(states) != 1 {
			return fmt.Errorf("import produced %d instance(s), want 1", len(states))
		}
		for key, value := range states[0].Attributes {
			if strings.HasPrefix(key, section+".") {
				return fmt.Errorf("imported state carries %s = %q, want %s null", key, value, section)
			}
		}
		return nil
	}
}

func testAccSettingConfig_igmpSnooping() string {
	return `
resource "unifi_network" "test" {
  name   = "test-igmp-network"
  subnet = "10.3.10.1/24"
  vlan   = 30
}

resource "unifi_setting" "test" {
  igmp_snooping = {
    enabled      = true
    network_ids  = [unifi_network.test.id]
    querier_mode = "OFF"
  }
}
`
}

func testAccSettingConfig_igmpSnoopingUpdate() string {
	return `
resource "unifi_network" "test" {
  name   = "test-igmp-network"
  subnet = "10.3.10.1/24"
  vlan   = 30
}

resource "unifi_setting" "test" {
  igmp_snooping = {
    enabled      = false
    network_ids  = [unifi_network.test.id]
    querier_mode = "OFF"
  }
}
`
}

// TestAccSettingResource_locale round-trips the timezone on a standalone
// controller. Inside UniFi OS the console owns the locale and refuses the
// write with api.err.NoEdit on 10.6 and 11 alike, so on that lane the test
// expects the provider's explanation instead.
func TestAccSettingResource_locale(t *testing.T) {
	lane, err := controllertest.LaneFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if lane == controllertest.LaneUOS {
		resource.Test(t, resource.TestCase{
			PreCheck:                 func() { preCheck(t) },
			ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
			Steps: []resource.TestStep{{
				Config: testAccSettingConfig_locale(),
				ExpectError: regexp.MustCompile(
					`this\s+console\s+manages\s+locale;\s+set\s+it\s+in\s+UniFi\s+OS\s+settings:\s+api\.err\.NoEdit`),
			}},
		})
		return
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_locale(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"locale.timezone",
						"America/Los_Angeles",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"locale.%",
					"locale.timezone",
				},
			},
			{
				Config: testAccSettingConfig_localeUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"locale.timezone",
						"America/New_York",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_locale() string {
	return `
resource "unifi_setting" "test" {
  locale = {
    timezone = "America/Los_Angeles"
  }
}
`
}

func testAccSettingConfig_localeUpdate() string {
	return `
resource "unifi_setting" "test" {
  locale = {
    timezone = "America/New_York"
  }
}
`
}

func TestAccSettingResource_globalNat(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_globalNat(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_nat.mode",
						"auto",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_nat.excluded_network_ids.#",
						"1",
					),
					resource.TestCheckResourceAttrPair(
						"unifi_setting.test", "global_nat.excluded_network_ids.0",
						"unifi_network.test", "id",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"global_nat.%",
					"global_nat.mode",
					"global_nat.excluded_network_ids",
				},
			},
			{
				Config: testAccSettingConfig_globalNatUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_nat.mode",
						"off",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_nat.excluded_network_ids.#",
						"1",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_globalNat() string {
	return `
resource "unifi_network" "test" {
  name   = "test-global-nat-network"
  subnet = "10.3.11.1/24"
  vlan   = 31
}

resource "unifi_setting" "test" {
  global_nat = {
    mode                 = "auto"
    excluded_network_ids = [unifi_network.test.id]
  }
}
`
}

func testAccSettingConfig_globalNatUpdate() string {
	return `
resource "unifi_network" "test" {
  name   = "test-global-nat-network"
  subnet = "10.3.11.1/24"
  vlan   = 31
}

resource "unifi_setting" "test" {
  global_nat = {
    mode                 = "off"
    excluded_network_ids = [unifi_network.test.id]
  }
}
`
}

func TestAccSettingResource_sslInspection(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_sslInspection(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ssl_inspection.state",
						"simple",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"ssl_inspection.%",
					"ssl_inspection.state",
				},
			},
			{
				Config: testAccSettingConfig_sslInspectionUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ssl_inspection.state",
						"off",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_sslInspection() string {
	return `
resource "unifi_setting" "test" {
  ssl_inspection = {
    state = "simple"
  }
}
`
}

func testAccSettingConfig_sslInspectionUpdate() string {
	return `
resource "unifi_setting" "test" {
  ssl_inspection = {
    state = "off"
  }
}
`
}

// TestAccSettingResource_ipsec exercises ikev2_reauthentication_method with
// the one value the SDK's own comment records as observed
// (make-before-break) plus IKEv2's other named rekey strategy
// (break-before-make); the schema carries no validator, so the controller
// itself is what could refuse the second value, not the provider.
//
// The simulation controller refuses the ipsec setting outright, matching
// settings.Ipsec's own doc comment that it is a newer-controller feature
// ahead of the locked field spec:
//
//	api.err.Invalid (400) for PUT https://localhost:34631/api/s/default/set/setting/ipsec
//	payload: {"ikev2_reauthentication_method":"make-before-break","key":"ipsec"}
func TestAccSettingResource_ipsec(t *testing.T) {
	// ipsec requires controller support beyond simulation/demo mode: the
	// simulation controller returns a 400 on the very first write.
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("the ipsec setting requires a real controller; set UNIFI_SKIP_CONTAINER to run")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_ipsec(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ipsec.ikev2_reauthentication_method",
						"make-before-break",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"ipsec.%",
					"ipsec.ikev2_reauthentication_method",
				},
			},
			{
				Config: testAccSettingConfig_ipsecUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ipsec.ikev2_reauthentication_method",
						"break-before-make",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_ipsec() string {
	return `
resource "unifi_setting" "test" {
  ipsec = {
    ikev2_reauthentication_method = "make-before-break"
  }
}
`
}

func testAccSettingConfig_ipsecUpdate() string {
	return `
resource "unifi_setting" "test" {
  ipsec = {
    ikev2_reauthentication_method = "break-before-make"
  }
}
`
}

// TestAccSettingResource_dashboard exercises layout_preference's full
// create/import/update lifecycle without touching widgets at all: see
// TestAccSettingResource_dashboardWidgets and dashboardKitSpec's own
// comment for why widgets cannot share this same update step.
func TestAccSettingResource_dashboard(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_dashboard(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dashboard.layout_preference",
						"manual",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"dashboard.%",
					"dashboard.layout_preference",
				},
			},
			{
				Config: testAccSettingConfig_dashboardUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dashboard.layout_preference",
						"auto",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_dashboard() string {
	return `
resource "unifi_setting" "test" {
  dashboard = {
    layout_preference = "manual"
  }
}
`
}

func testAccSettingConfig_dashboardUpdate() string {
	return `
resource "unifi_setting" "test" {
  dashboard = {
    layout_preference = "auto"
  }
}
`
}

// TestAccSettingResource_dashboardWidgets exercises widgets create and
// import only, deliberately with no update step: the controller was
// measured (with UpdateSettingFields, outside Terraform) accepting a
// widgets write only on a dashboard document's first write ever, then
// silently dropping the whole array on every write after that -- not just
// the entry that changed, and not just when the value actually changes;
// even a write naming only layout_preference clears it. No error is
// returned either time, so this cannot be told apart from success at the
// wire level; it can only be told apart by reading back what the
// controller actually stored:
//
//	after the first write: {"layout_preference":"manual","widgets":[{"enabled":true,"name":"cybersecure"}]}
//	after any write after that: {"layout_preference":"auto"} -- widgets is gone
//
// A second Terraform apply that touches this resource in any way, even to
// change an unrelated attribute, would therefore always report "provider
// produced inconsistent result after apply" against this controller,
// regardless of what the provider sends -- which is why this test has no
// update step. See dashboardKitSpec's own comment.
func TestAccSettingResource_dashboardWidgets(t *testing.T) {
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("dashboard widgets do not survive a second write on the simulation controller; " +
			"set UNIFI_SKIP_CONTAINER to run against a real controller")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_dashboardWidgets(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dashboard.widgets.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dashboard.widgets.0.name",
						"cybersecure",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"dashboard.widgets.0.enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"dashboard.%",
					"dashboard.widgets.#",
					"dashboard.widgets.0.%",
					"dashboard.widgets.0.name",
					"dashboard.widgets.0.enabled",
				},
			},
		},
	})
}

func testAccSettingConfig_dashboardWidgets() string {
	return `
resource "unifi_setting" "test" {
  dashboard = {
    widgets = [
      {
        name    = "cybersecure"
        enabled = true
      },
    ]
  }
}
`
}

func TestAccSettingResource_etherLighting(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_etherLighting(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.speed_overrides.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.speed_overrides.0.key",
						"GbE",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.speed_overrides.0.raw_color_hex",
						"00FF00",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.network_overrides.#",
						"1",
					),
					resource.TestCheckResourceAttrPair(
						"unifi_setting.test", "ether_lighting.network_overrides.0.key",
						"unifi_network.test", "id",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.network_overrides.0.raw_color_hex",
						"FF0000",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"ether_lighting.%",
					"ether_lighting.speed_overrides.#",
					"ether_lighting.speed_overrides.0.%",
					"ether_lighting.speed_overrides.0.key",
					"ether_lighting.speed_overrides.0.raw_color_hex",
					"ether_lighting.network_overrides.#",
					"ether_lighting.network_overrides.0.%",
					"ether_lighting.network_overrides.0.key",
					"ether_lighting.network_overrides.0.raw_color_hex",
				},
			},
			{
				Config: testAccSettingConfig_etherLightingUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"ether_lighting.speed_overrides.0.raw_color_hex",
						"0000FF",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_etherLighting() string {
	return `
resource "unifi_network" "test" {
  name   = "test-ether-lighting-network"
  subnet = "10.3.12.1/24"
  vlan   = 32
}

resource "unifi_setting" "test" {
  ether_lighting = {
    speed_overrides = [
      {
        key           = "GbE"
        raw_color_hex = "00FF00"
      },
    ]
    network_overrides = [
      {
        key           = unifi_network.test.id
        raw_color_hex = "FF0000"
      },
    ]
  }
}
`
}

func testAccSettingConfig_etherLightingUpdate() string {
	return `
resource "unifi_network" "test" {
  name   = "test-ether-lighting-network"
  subnet = "10.3.12.1/24"
  vlan   = 32
}

resource "unifi_setting" "test" {
  ether_lighting = {
    speed_overrides = [
      {
        key           = "GbE"
        raw_color_hex = "0000FF"
      },
    ]
    network_overrides = [
      {
        key           = unifi_network.test.id
        raw_color_hex = "FF0000"
      },
    ]
  }
}
`
}

// TestAccSettingResource_globalNetwork exercises default_security_posture
// with the one value the SDK's own comment records as observed
// (ALLOW_ALL) plus a second plausible posture for the update step; the
// schema carries no validator, so the controller itself is what could
// refuse the second value, not the provider.
//
// The controller generation this provider is built against refuses the
// global_network setting outright, matching settings.GlobalNetwork's own
// doc comment that it is a newer-controller feature ahead of the locked
// field spec (the same story as ipsec's own skip):
//
//	api.err.Invalid (400) for PUT https://localhost:34680/api/s/default/set/setting/global_network
//	payload: {"default_security_posture":"ALLOW_ALL","key":"global_network"}
func TestAccSettingResource_globalNetwork(t *testing.T) {
	// global_network requires controller support beyond simulation/demo
	// mode: the simulation controller returns a 400 on the very first
	// write.
	if os.Getenv("UNIFI_SKIP_CONTAINER") == "" {
		t.Skip("the global_network setting requires a real controller; set UNIFI_SKIP_CONTAINER to run")
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_globalNetwork(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_network.default_security_posture",
						"ALLOW_ALL",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"global_network.%",
					"global_network.default_security_posture",
				},
			},
			{
				Config: testAccSettingConfig_globalNetworkUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_network.default_security_posture",
						"BLOCK_ALL",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_globalNetwork() string {
	return `
resource "unifi_setting" "test" {
  global_network = {
    default_security_posture = "ALLOW_ALL"
  }
}
`
}

func testAccSettingConfig_globalNetworkUpdate() string {
	return `
resource "unifi_setting" "test" {
  global_network = {
    default_security_posture = "BLOCK_ALL"
  }
}
`
}

// TestAccSettingResource_trafficFlow exercises all four of traffic_flow's
// force-emitted bools together, flipping every one on the update step to
// prove the masked write carries whichever subset the plan actually
// touches.
func TestAccSettingResource_trafficFlow(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_trafficFlow(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.enabled_allowed_traffic",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.gateway_dns_enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.unifi_device_management_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.unifi_services_enabled",
						"false",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"traffic_flow.%",
					"traffic_flow.enabled_allowed_traffic",
					"traffic_flow.gateway_dns_enabled",
					"traffic_flow.unifi_device_management_enabled",
					"traffic_flow.unifi_services_enabled",
				},
			},
			{
				Config: testAccSettingConfig_trafficFlowUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.enabled_allowed_traffic",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.gateway_dns_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.unifi_device_management_enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"traffic_flow.unifi_services_enabled",
						"true",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_trafficFlow() string {
	return `
resource "unifi_setting" "test" {
  traffic_flow = {
    enabled_allowed_traffic         = true
    gateway_dns_enabled             = false
    unifi_device_management_enabled = true
    unifi_services_enabled          = false
  }
}
`
}

func testAccSettingConfig_trafficFlowUpdate() string {
	return `
resource "unifi_setting" "test" {
  traffic_flow = {
    enabled_allowed_traffic         = false
    gateway_dns_enabled             = true
    unifi_device_management_enabled = false
    unifi_services_enabled          = true
  }
}
`
}

// TestAccSettingResource_mdns exercises mode = "custom" with both
// custom_services and predefined_services populated, then an update that
// switches mode to "auto" and clears both lists -- the shape a
// mode-driven transition takes in HCL: the practitioner explicitly empties
// the lists that stop being authoritative rather than leaving them set
// under a mode that no longer consults them, since this section applies no
// plan-time coupling between mode and the lists (see mdnsKitSpec's own
// comment).
func TestAccSettingResource_mdns(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_mdns(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.mode",
						"custom",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.custom_services.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.custom_services.0.address",
						"_myservice._tcp.local",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.custom_services.0.name",
						"my service",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.predefined_services.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.predefined_services.0.code",
						"printers",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"mdns.%",
					"mdns.mode",
					"mdns.custom_services.#",
					"mdns.custom_services.0.%",
					"mdns.custom_services.0.address",
					"mdns.custom_services.0.name",
					"mdns.predefined_services.#",
					"mdns.predefined_services.0.%",
					"mdns.predefined_services.0.code",
				},
			},
			{
				Config: testAccSettingConfig_mdnsUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.mode",
						"auto",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.custom_services.#",
						"0",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"mdns.predefined_services.#",
						"0",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_mdns() string {
	return `
resource "unifi_setting" "test" {
  mdns = {
    mode = "custom"
    custom_services = [
      {
        address = "_myservice._tcp.local"
        name    = "my service"
      },
    ]
    predefined_services = [
      {
        code = "printers"
      },
    ]
  }
}
`
}

func testAccSettingConfig_mdnsUpdate() string {
	return `
resource "unifi_setting" "test" {
  mdns = {
    mode                = "auto"
    custom_services     = []
    predefined_services = []
  }
}
`
}

// TestAccSettingResource_mdnsRejectsNonCustomModeWithServices proves the
// shape reproduced against the live controller in review -- mode changed
// away from "custom" while custom_services (or predefined_services) is
// left non-empty -- is refused at plan time, naming the offending
// attribute, instead of reaching the controller and failing afterwards as
// an inconsistent result that looks like a provider bug (validateMdnsConfig,
// setting_mdns_validate.go).
//
// PlanOnly is the assertion that matters here: it never reaches the
// controller, the same idiom TestAccNetworkFramework_purposeConflict uses
// (network_resource_test.go).
func TestAccSettingResource_mdnsRejectsNonCustomModeWithServices(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccSettingConfig_mdnsAutoWithCustomServices(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`mDNS Custom Services Requires mode`),
			},
			{
				Config:      testAccSettingConfig_mdnsAutoWithPredefinedServices(),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`mDNS Predefined Services Requires mode`),
			},
		},
	})
}

func testAccSettingConfig_mdnsAutoWithCustomServices() string {
	return `
resource "unifi_setting" "test" {
  mdns = {
    mode = "auto"
    custom_services = [
      {
        address = "_myservice._tcp.local"
        name    = "my service"
      },
    ]
  }
}
`
}

func testAccSettingConfig_mdnsAutoWithPredefinedServices() string {
	return `
resource "unifi_setting" "test" {
  mdns = {
    mode = "auto"
    predefined_services = [
      {
        code = "printers"
      },
    ]
  }
}
`
}

// TestAccSettingResource_teleport exercises enabled and subnet_cidr
// together, then an update that disables teleport while clearing
// subnet_cidr back to empty -- the shape subnet_cidr's own wire pattern
// accepts either way, since this section applies no plan-time coupling
// between the two attributes (see teleportKitSpec's own comment).
func TestAccSettingResource_teleport(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_teleport(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"teleport.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"teleport.subnet_cidr",
						"10.200.0.0/24",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"teleport.%",
					"teleport.enabled",
					"teleport.subnet_cidr",
				},
			},
			{
				Config: testAccSettingConfig_teleportUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"teleport.enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"teleport.subnet_cidr",
						"",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_teleport() string {
	return `
resource "unifi_setting" "test" {
  teleport = {
    enabled     = true
    subnet_cidr = "10.200.0.0/24"
  }
}
`
}

func testAccSettingConfig_teleportUpdate() string {
	return `
resource "unifi_setting" "test" {
  teleport = {
    enabled     = false
    subnet_cidr = ""
  }
}
`
}

// TestAccSettingResource_magicSiteToSiteVpn exercises the one field
// settings.MagicSiteToSiteVpn actually carries -- enabled -- through a
// create/import/update lifecycle. See
// setting_magic_site_to_site_vpn_descriptor.go's own comment: the dispatch
// brief's premise of a controller-generated secret field does not hold
// against the pinned SDK's generated struct.
func TestAccSettingResource_magicSiteToSiteVpn(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_magicSiteToSiteVpn(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"magic_site_to_site_vpn.enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"magic_site_to_site_vpn.%",
					"magic_site_to_site_vpn.enabled",
				},
			},
			{
				Config: testAccSettingConfig_magicSiteToSiteVpnUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"magic_site_to_site_vpn.enabled",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_magicSiteToSiteVpn() string {
	return `
resource "unifi_setting" "test" {
  magic_site_to_site_vpn = {
    enabled = true
  }
}
`
}

func testAccSettingConfig_magicSiteToSiteVpnUpdate() string {
	return `
resource "unifi_setting" "test" {
  magic_site_to_site_vpn = {
    enabled = false
  }
}
`
}

// TestAccSettingResource_globalSwitch exercises a representative subset of
// global_switch's fourteen exposed attributes: a plain bool
// (jumboframe_enabled), the stp_version enum, and both Int64PtrFields
// (link_debounce set to 0 -- proving the controller accepts the literal
// zero its own pattern allows and confirming this section needs no
// OmitZero, the finding recorded in the task report -- and
// poe_staging_delay_msec set to a non-zero member of its own OneOf).
// jumboframe_enabled substitutes for dot1x_portctrl_enabled, the bool
// originally intended here: measured directly against the pinned
// controller, dot1x_portctrl_enabled = true with no radiusprofile_id
// configured is refused with api.err.MissingRadiusProfileId -- 802.1X
// port control needs a RADIUS profile to authenticate against, a
// precondition out of scope for this representative-subset test.
//
// Neither list field is exercised live. switch_exclusions: measured
// directly against the pinned controller, a synthetic MAC not belonging to
// a real, known switch device is refused with
// api.err.InvalidDevicesInSwitchExclusions -- the field validates its own
// MAC-shaped pattern at plan time but the controller additionally
// validates switch-device membership at apply time, which this dispatch's
// harness has no adopted switch device to satisfy (unifi_device with
// UNIFI_ACC_DEVICE_MAC adopts the fleet's one switch, but pulling that
// machinery in for one field is out of scope here). acl_l3_isolation:
// measured directly against the pinned controller, even one entry naming
// two genuinely distinct real networks as source and destination is
// refused with api.err.OverMaxEntriesOfGlobalAcl -- this controller
// generation appears to cap global L3 ACL entries below 1, or requires a
// precondition this dispatch did not identify. Both fields' wire mapping
// is still covered by the mask-pin and conformance tests.
func TestAccSettingResource_globalSwitch(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_globalSwitch(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.jumboframe_enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.stp_version",
						"rstp",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.link_debounce",
						"0",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.poe_staging_delay_msec",
						"800",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// global_switch has no AfterReceive (an unconditional mirror,
				// like most sections in this batch), so every attribute reads
				// back a real, concrete value from the controller even when
				// this test never configured it -- a BoolField never nulls (a
				// false is a value, per its own doc comment) and a KeepZero
				// StringField/ObjectListField/StringListField reads an absent
				// controller value as "" or an empty list, not null. Import
				// cannot rehydrate section presence ahead of Read (see
				// settingResource.ImportState's own comment), so EVERY one of
				// those concrete values -- not just the ones this test
				// configured -- disagrees with the null the post-import
				// refresh produces. Every attribute the schema declares is
				// listed here for that reason, matching traffic_flow's own
				// all-bools section (whose test happens to configure all
				// four, so this same shape wasn't visible there).
				ImportStateVerifyIgnore: []string{
					"global_switch.%",
					"global_switch.acl_l3_isolation.#",
					"global_switch.auto_stp_edge_detection_enabled",
					"global_switch.dhcp_snoop",
					"global_switch.dot1x_fallback_networkconf_id",
					"global_switch.dot1x_portctrl_enabled",
					"global_switch.flood_known_protocols",
					"global_switch.flowctrl_enabled",
					"global_switch.forward_unknown_mcast_router_ports",
					"global_switch.jumboframe_enabled",
					"global_switch.stp_version",
					"global_switch.link_debounce",
					"global_switch.poe_staging_delay_msec",
					"global_switch.radiusprofile_id",
					"global_switch.switch_exclusions.#",
				},
			},
			{
				Config: testAccSettingConfig_globalSwitchUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.jumboframe_enabled",
						"false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_switch.stp_version",
						"disabled",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_globalSwitch() string {
	return `
resource "unifi_setting" "test" {
  global_switch = {
    jumboframe_enabled     = true
    stp_version            = "rstp"
    link_debounce          = 0
    poe_staging_delay_msec = 800
  }
}
`
}

func testAccSettingConfig_globalSwitchUpdate() string {
	return `
resource "unifi_setting" "test" {
  global_switch = {
    jumboframe_enabled     = false
    stp_version            = "disabled"
    link_debounce          = 0
    poe_staging_delay_msec = 800
  }
}
`
}

// TestAccSettingResource_netflow exercises a representative subset of
// netflow's eleven exposed attributes: enabled paired with network_ids (the
// controller refuses `enabled = true` with no networks named --
// api.err.NetflowNetworkIdsRequired, the partial-exercisability finding
// this dispatch's own plan recorded -- so every step here names a real
// network alongside enabled), the sampling_mode and version enums, and two
// of the four OmitZero-guarded Int64PtrFields (port, sampling_rate) set to
// non-zero legal values -- global_switch's own test already proves the
// "0 is legal" side of this class, so this one proves the "reaches the
// wire, accepted" side for a field where 0 is NOT legal.
func TestAccSettingResource_netflow(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_netflow(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.network_ids.#",
						"1",
					),
					resource.TestCheckResourceAttrPair(
						"unifi_setting.test", "netflow.network_ids.0",
						"unifi_network.test", "id",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.sampling_mode",
						"random",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.sampling_rate",
						"100",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.port",
						"2055",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.version",
						"9",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.server",
						"10.5.10.5",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"netflow.%",
					"netflow.enabled",
					"netflow.network_ids.#",
					"netflow.network_ids.0",
					"netflow.sampling_mode",
					"netflow.sampling_rate",
					"netflow.port",
					"netflow.version",
					"netflow.server",
					// Measured, not assumed: creating the netflow document at
					// all -- even naming only the fields above -- makes the
					// controller populate these three with its own non-zero
					// defaults (auto_engine_id_enabled = true, export_frequency
					// = 5, refresh_rate = 20). netflow carries no AfterReceive
					// (unlike radio_ai, it isn't co-managed), so the
					// unconditional mirror faithfully reads those controller
					// defaults into state; import's own "sections aren't
					// rehydrated ahead of Read" behaviour then makes them
					// disagree with the pre-import state the same way every
					// other attribute here does.
					"netflow.auto_engine_id_enabled",
					"netflow.export_frequency",
					"netflow.refresh_rate",
				},
			},
			{
				Config: testAccSettingConfig_netflowUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.sampling_mode",
						"deterministic",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.version",
						"10",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"netflow.port",
						"2056",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_netflow() string {
	return `
resource "unifi_network" "test" {
  name   = "test-netflow-network"
  subnet = "10.5.10.1/24"
  vlan   = 50
}

resource "unifi_setting" "test" {
  netflow = {
    enabled       = true
    network_ids   = [unifi_network.test.id]
    sampling_mode = "random"
    sampling_rate = 100
    port          = 2055
    version       = 9
    server        = "10.5.10.5"
  }
}
`
}

func testAccSettingConfig_netflowUpdate() string {
	return `
resource "unifi_network" "test" {
  name   = "test-netflow-network"
  subnet = "10.5.10.1/24"
  vlan   = 50
}

resource "unifi_setting" "test" {
  netflow = {
    enabled       = true
    network_ids   = [unifi_network.test.id]
    sampling_mode = "deterministic"
    sampling_rate = 100
    port          = 2056
    version       = 10
    server        = "10.5.10.5"
  }
}
`
}

// TestAccSettingResource_radioAi exercises radio_ai's CoManaged shape: this
// section is co-managed by the controller's own AI channel/power
// optimization, so radioAiAfterReceive plan-conditions every attribute
// rather than mirroring unconditionally (see
// setting_radio_ai_descriptor.go's own comment). Per this dispatch's brief,
// the test asserts only the attributes it configured -- enabled,
// setting_preference, one StringListField (radios), and one
// channels_blacklist entry, covering the ObjectListField and its nested
// Int64 members (channel, channel_width), whose compiler-derived OneOf and
// this section's own zero-guard both get a live round trip here.
//
// channels_na (and, by the same shape, the other four Int64ListFields) is
// deliberately NOT exercised live: measured directly against the pinned
// controller, `enabled = true` alone -- with no auto_channel_presets_type
// and no radios_configuration configured -- makes the controller rewrite
// channels_na to a much larger channel set on the very same apply that
// created it. That fails Terraform's own plan/apply consistency check for
// a CONFIGURED (not just computed) attribute: the framework requires an
// apply to return exactly the plan's own known value unless the field was
// Unknown at plan time, and radioAiAfterReceive's plan-conditioned nulling
// only protects an UNCONFIGURED attribute, by design -- a configured one
// showing drift is supposed to surface on the NEXT plan, not fail the
// apply that set it. This is Int64ListField's own genuine live interaction
// with the AI feature actually running, not a defect in the nulling logic;
// this dispatch did not have the budget to fully characterize which
// combination of fields avoids it, so channels_na's wire mapping is
// covered by the unit/conformance tests instead
// (TestEverySettingSectionPassesTheConformanceInstruments/radio_ai,
// TestInt64ListFieldRoundTrips) and by
// TestRadioAiAfterReceiveNullsEveryUnconfiguredAttribute's direct proof
// that an UNCONFIGURED channels_na is genuinely nulled.
func TestAccSettingResource_radioAi(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_radioAi(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.setting_preference",
						"manual",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.radios.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.radios.0",
						"na",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.channels_blacklist.#",
						"1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.channels_blacklist.0.channel",
						"100",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.channels_blacklist.0.channel_width",
						"20",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.channels_blacklist.0.radio",
						"na",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"radio_ai.%",
					"radio_ai.enabled",
					"radio_ai.setting_preference",
					"radio_ai.radios.#",
					"radio_ai.radios.0",
					"radio_ai.channels_blacklist.#",
					"radio_ai.channels_blacklist.0.%",
					"radio_ai.channels_blacklist.0.channel",
					"radio_ai.channels_blacklist.0.channel_width",
					"radio_ai.channels_blacklist.0.radio",
				},
			},
			{
				Config: testAccSettingConfig_radioAiUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.setting_preference",
						"auto",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"radio_ai.channels_blacklist.0.channel",
						"104",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_radioAi() string {
	return `
resource "unifi_setting" "test" {
  radio_ai = {
    enabled            = true
    setting_preference = "manual"
    radios             = ["na"]
    channels_blacklist = [
      {
        channel       = 100
        channel_width = 20
        radio         = "na"
      }
    ]
  }
}
`
}

func testAccSettingConfig_radioAiUpdate() string {
	return `
resource "unifi_setting" "test" {
  radio_ai = {
    enabled            = true
    setting_preference = "auto"
    radios             = ["na"]
    channels_blacklist = [
      {
        channel       = 104
        channel_width = 20
        radio         = "na"
      }
    ]
  }
}
`
}

// TestAccSettingResource_snmp exercises snmp's whole surface -- Task 0's
// live-controller probe (this dispatch's own, run before this file was
// written) found the controller echoes community and password back
// verbatim, no mask and no hash, so both are radius-shaped secrets rather
// than mgmt-shaped ones. That is exactly why this test never asserts either
// value: per the brief, an acceptance test over a secret the controller
// echoes must prove the apply is clean and that a non-secret attribute
// (username) round-trips, not pin the echoed bytes in a check a future
// controller change could turn into a false pass. Every attribute is
// configured so the apply itself proves the write reaches the wire and the
// read decodes without error.
func TestAccSettingResource_snmp(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_snmp(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"snmp.enabled",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"snmp.enabled_v3",
						"true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"snmp.username",
						"test-user",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					// SpecSection.Read only fetches a section when
					// Configured(plan) is true; import's state has just id
					// set, so snmp reads back null instead of the applied
					// values -- the same reason radius's own import step
					// ignores every one of its attributes, not only secret.
					"snmp.%",
					"snmp.community", // Sensitive, and never asserted anyway.
					"snmp.enabled",
					"snmp.enabled_v3",
					"snmp.password", // Sensitive, and never asserted anyway.
					"snmp.username",
				},
			},
		},
	})
}

func testAccSettingConfig_snmp() string {
	return `
resource "unifi_setting" "test" {
  snmp = {
    enabled    = true
    enabled_v3 = true
    community  = "test-community-9f2b1e"
    username   = "test-user"
    password   = "test-password-9f2b1e"
  }
}
`
}

// TestAccSettingResource_guestAccess exercises Task 2's 21 core scalars,
// Task 3's 18 x_-prefixed fields, Task 4's 20 fields and Task 5's 31
// portal_customized_* fields (.superpowers/sdd/plan-r2b-guest-access) live:
// portal access/mode,
// post-auth redirect, session expiry (including the two #303-guarded ints,
// expire_number/expire_unit), the RADIUS guest-auth group (including its own
// #303-guarded radius_disconnect_port), password_enabled, voucher_enabled,
// payment_enabled, gateway, every one of the section's 18 secrets/identifiers
// (the portal password, four social-login secrets, and thirteen
// payment-gateway credentials across six gateways), and Task 4's network
// scoping, social-login companions, payment-gateway sandbox switches and
// three stragglers. A real apply against a validating controller is what the
// unit-level OmitZero and Elide tests (setting_guest_access_descriptor_test.go)
// cannot prove on their own: if the write guard ever regressed and let a
// literal 0 reach the wire for expire_number, expire_unit or
// radius_disconnect_port, this step would fail outright against the
// controller's own rejection of that value, not just leave a Go assertion
// red. This is in fact exactly how Task 4's own allowed_subnet_ and
// restricted_subnet_ were caught and withdrawn: both were in the brief's
// original 22, both passed every unit-level check (nothing in this
// codebase's own conformance tooling can know a controller's write-side
// schema rejects a key its read-side type still declares), and only this
// live step's api.err.InvalidKey exposed it. Per the brief, this test never
// asserts any of the 18 secrets' echoed values -- Task 0's live probe
// already pinned that behaviour once, and re-asserting it here would only
// turn a future controller change into a false failure. The update step's
// config (testAccSettingConfig_guestAccessUpdate) omits every one of the 18,
// which is what proves an unconfigured secret is forced null rather than
// carrying the controller's prior value into state. Task 4's 20 fields and
// Task 5's 31 are none of them secrets, so they are asserted directly in the
// Check block below, the same way Task 2's 21 are. Task 5's own
// portal_customized_box_radius is deliberately configured as an explicit 0
// (a legal corner radius, unlike box_opacity's and logo_size's own
// controller-rejected zero): a real apply is the only way to prove that
// value actually reaches the controller and round-trips back, rather than
// being silently dropped the way it would be if this field wrongly carried
// the #303 OmitZero guard.
func TestAccSettingResource_guestAccess(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_guestAccess(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.portal_enabled", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.auth", "hotspot"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.password_enabled", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.voucher_enabled", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.payment_enabled", "false"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.ec_enabled", "false"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.redirect_enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.redirect_url", "https://example.com/welcome",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.expire", "custom"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.expire_number", "30"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.expire_unit", "60"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.radius_enabled", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.radius_auth_type", "chap"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.radius_disconnect_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.radius_disconnect_port", "3799",
					),
					// Task 4's 20 fields. allowed_subnet_ and restricted_subnet_
					// are not here: a live apply against the pinned controller
					// rejected both with api.err.InvalidKey (see
					// setting_guest_access_descriptor.go's own comment), so
					// they were withdrawn back to omitted rather than shipped.
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.restricted_dns_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.restricted_dns_servers.#", "2",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.restricted_dns_servers.0", "1.1.1.1",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.restricted_dns_servers.1", "8.8.8.8",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.facebook_enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.facebook_app_id", "acctest-facebook-app-id-9f2b1e",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.facebook_scope_email", "true",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.google_enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.google_client_id", "acctest-google-client-id-9f2b1e",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.google_domain", "example.com",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.google_scope_email", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.wechat_enabled", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.wechat_app_id", "acctest-wechat-app-id-9f2b1e",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.wechat_shop_id", "acctest-wechat-shop-id-9f2b1e",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.authorize_use_sandbox", "true",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.ippay_use_sandbox", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.merchantwarrior_use_sandbox", "true",
					),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.paypal_use_sandbox", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.quickpay_testmode", "true"),
					// auth_url is not configured or asserted here: a live probe
					// found the controller silently discards it unless `auth`
					// is `custom` (api.err.CustomAuthMissingExternalServer
					// otherwise names custom_ip as the other field that
					// combination needs) -- this step's own auth is `hotspot`,
					// the same reason expire_number/expire_unit need expire =
					// custom below. auth_url's round trip is still covered at
					// the unit level
					// (TestGuestAccessNetworkScopingSocialLoginPaymentAndStragglersRoundTrip).
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.custom_ip", "203.0.113.5"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.voucher_customized", "true",
					),
					// Task 5's 31 portal_customized_* fields.
					// portal_customized_box_radius is deliberately 0: its own
					// constraint has a minimum of 0, unlike box_opacity (min 1)
					// and logo_size (min 64), so this is the live proof that an
					// explicit 0 reaches the controller and round-trips back,
					// rather than being silently elided the way it would be if
					// this field wrongly carried an OmitZero guard.
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.portal_customized", "true"),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_authentication_text",
						"Please sign in to continue",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_bg_color", "#f5f5f5",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_bg_image_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_bg_image_filename",
						"acctest-background-9f2b1e.jpg",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_bg_image_tile", "false",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_bg_type", "image",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_box_color", "#ffffff",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_box_link_color", "#0066cc",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_box_opacity", "90",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_box_radius", "0",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_box_text_color", "#222222",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_button_color", "#0066cc",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_button_text", "Continue",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_button_text_color", "#ffffff",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_languages.#", "2",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_languages.0", "en",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_languages.1", "zh-CN",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_link_color", "#0066cc",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_logo_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_logo_filename",
						"acctest-logo-9f2b1e.png",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_logo_position", "center",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_logo_size", "96",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_success_text", "You're connected",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_text_color", "#333333",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_title", "Guest Wi-Fi",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_tos",
						"By connecting you agree to acceptable use.",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_tos_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_unsplash_author_name", "Jane Doe",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_unsplash_author_username", "janedoe",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_welcome_text",
						"Welcome to our guest network",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_welcome_text_enabled", "true",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test", "guest_access.portal_customized_welcome_text_position", "under_logo",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					// SpecSection.Read only fetches a section when
					// Configured(plan) is true; import's state has just id
					// set, so guest_access reads back null instead of the
					// applied values -- the same reason every other
					// section's import step ignores its own attributes.
					"guest_access.%",
					"guest_access.auth",
					"guest_access.auth_url",
					"guest_access.authorize_loginid",
					"guest_access.authorize_transactionkey",
					"guest_access.authorize_use_sandbox",
					"guest_access.custom_ip",
					"guest_access.ec_enabled",
					"guest_access.expire",
					"guest_access.expire_number",
					"guest_access.expire_unit",
					"guest_access.facebook_app_id",
					"guest_access.facebook_app_secret",
					"guest_access.facebook_enabled",
					"guest_access.facebook_scope_email",
					"guest_access.gateway",
					"guest_access.google_client_id",
					"guest_access.google_client_secret",
					"guest_access.google_domain",
					"guest_access.google_enabled",
					"guest_access.google_scope_email",
					"guest_access.ippay_terminalid",
					"guest_access.ippay_use_sandbox",
					"guest_access.merchantwarrior_apikey",
					"guest_access.merchantwarrior_apipassphrase",
					"guest_access.merchantwarrior_merchantuuid",
					"guest_access.merchantwarrior_use_sandbox",
					"guest_access.password",
					"guest_access.password_enabled",
					"guest_access.payment_enabled",
					"guest_access.paypal_password",
					"guest_access.paypal_signature",
					"guest_access.paypal_use_sandbox",
					"guest_access.paypal_username",
					"guest_access.portal_customized",
					"guest_access.portal_customized_authentication_text",
					"guest_access.portal_customized_bg_color",
					"guest_access.portal_customized_bg_image_enabled",
					"guest_access.portal_customized_bg_image_filename",
					"guest_access.portal_customized_bg_image_tile",
					"guest_access.portal_customized_bg_type",
					"guest_access.portal_customized_box_color",
					"guest_access.portal_customized_box_link_color",
					"guest_access.portal_customized_box_opacity",
					"guest_access.portal_customized_box_radius",
					"guest_access.portal_customized_box_text_color",
					"guest_access.portal_customized_button_color",
					"guest_access.portal_customized_button_text",
					"guest_access.portal_customized_button_text_color",
					"guest_access.portal_customized_languages",
					"guest_access.portal_customized_link_color",
					"guest_access.portal_customized_logo_enabled",
					"guest_access.portal_customized_logo_filename",
					"guest_access.portal_customized_logo_position",
					"guest_access.portal_customized_logo_size",
					"guest_access.portal_customized_success_text",
					"guest_access.portal_customized_text_color",
					"guest_access.portal_customized_title",
					"guest_access.portal_customized_tos",
					"guest_access.portal_customized_tos_enabled",
					"guest_access.portal_customized_unsplash_author_name",
					"guest_access.portal_customized_unsplash_author_username",
					"guest_access.portal_customized_welcome_text",
					"guest_access.portal_customized_welcome_text_enabled",
					"guest_access.portal_customized_welcome_text_position",
					"guest_access.portal_enabled",
					"guest_access.portal_hostname",
					"guest_access.portal_use_hostname",
					"guest_access.quickpay_agreementid",
					"guest_access.quickpay_apikey",
					"guest_access.quickpay_merchantid",
					"guest_access.quickpay_testmode",
					"guest_access.radius_auth_type",
					"guest_access.radius_disconnect_enabled",
					"guest_access.radius_disconnect_port",
					"guest_access.radius_enabled",
					"guest_access.radiusprofile_id",
					"guest_access.redirect_enabled",
					"guest_access.redirect_https",
					"guest_access.redirect_to_https",
					"guest_access.redirect_url",
					"guest_access.restricted_dns_enabled",
					"guest_access.restricted_dns_servers",
					"guest_access.stripe_api_key",
					"guest_access.voucher_customized",
					"guest_access.voucher_enabled",
					"guest_access.wechat_app_id",
					"guest_access.wechat_app_secret",
					"guest_access.wechat_enabled",
					"guest_access.wechat_secret_key",
					"guest_access.wechat_shop_id",
				},
			},
			{
				Config: testAccSettingConfig_guestAccessUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.auth", "none"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.payment_enabled", "true"),
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.gateway", "stripe"),
					// expire_number, expire_unit and radius_disconnect_port
					// are absent from this step's config -- the #303 write
					// guard means that must apply cleanly rather than send a
					// literal 0 the controller's own validators reject
					// (expire_number wants a leading 1-9 or 1000000,
					// expire_unit is the enum 1/60/1440,
					// radius_disconnect_port has a minimum of 1).
					resource.TestCheckResourceAttr("unifi_setting.test", "guest_access.radius_enabled", "false"),
					// This step's config (testAccSettingConfig_guestAccessUpdate)
					// omits every one of the 18 secrets the previous step set --
					// the live proof that guestAccessAfterReceive forces an
					// unconfigured secret null rather than carrying the
					// controller's previously-written value into state. One
					// representative from each of the three groups (the portal
					// password, a social-login secret, and a payment-gateway
					// credential/identifier) stands in for all 18; the unit-level
					// TestGuestAccessAfterReceiveKeepsThePlansSecretWhenNamed
					// already covers every one of them in isolation.
					resource.TestCheckNoResourceAttr("unifi_setting.test", "guest_access.password"),
					resource.TestCheckNoResourceAttr("unifi_setting.test", "guest_access.wechat_app_secret"),
					resource.TestCheckNoResourceAttr("unifi_setting.test", "guest_access.stripe_api_key"),
					resource.TestCheckNoResourceAttr("unifi_setting.test", "guest_access.authorize_loginid"),
				),
			},
		},
	})
}

func testAccSettingConfig_guestAccess() string {
	return `
resource "unifi_setting" "test" {
  guest_access = {
    portal_enabled             = true
    auth                       = "hotspot"
    password_enabled           = true
    voucher_enabled            = true
    payment_enabled            = false
    ec_enabled                 = false
    redirect_enabled           = true
    redirect_url               = "https://example.com/welcome"
    expire                     = "custom"
    expire_number               = 30
    expire_unit                = 60
    radius_enabled             = true
    radius_auth_type           = "chap"
    radius_disconnect_enabled  = true
    radius_disconnect_port     = 3799

    # Task 3's 18 x_-prefixed fields. Values are synthetic acceptance-test
    # markers, not real credentials -- per the brief, this test never asserts
    # any of them back (see the Check list above and this function's own doc
    # comment), only that the apply is clean.
    password                      = "acctest-password-9f2b1e"
    facebook_app_secret           = "acctest-facebook-app-secret-9f2b1e"
    google_client_secret          = "acctest-google-client-secret-9f2b1e"
    wechat_app_secret             = "acctest-wechat-app-secret-9f2b1e"
    wechat_secret_key             = "acctest-wechat-secret-key-9f2b1e"
    authorize_loginid             = "acctest-authorize-loginid-9f2b1e"
    authorize_transactionkey      = "acctest-authorize-transactionkey-9f2b1e"
    paypal_username               = "acctest-paypal-username-9f2b1e"
    paypal_password               = "acctest-paypal-password-9f2b1e"
    paypal_signature              = "acctest-paypal-signature-9f2b1e"
    quickpay_agreementid          = "acctest-quickpay-agreementid-9f2b1e"
    quickpay_merchantid           = "acctest-quickpay-merchantid-9f2b1e"
    quickpay_apikey               = "acctest-quickpay-apikey-9f2b1e"
    merchantwarrior_merchantuuid  = "acctest-merchantwarrior-merchantuuid-9f2b1e"
    merchantwarrior_apikey        = "acctest-merchantwarrior-apikey-9f2b1e"
    merchantwarrior_apipassphrase = "acctest-merchantwarrior-apipassphrase-9f2b1e"
    ippay_terminalid              = "acctest-ippay-terminalid-9f2b1e"
    stripe_api_key                = "acctest-stripe-api-key-9f2b1e"

    # Task 4's 20 fields: network scoping, social-login companions,
    # payment-gateway sandbox/test switches and three stragglers. None of
    # these are secrets, so the Check block above asserts every one of them
    # back. allowed_subnet_ and restricted_subnet_ are not here -- a live
    # apply against the pinned controller rejected both with
    # api.err.InvalidKey, so they were withdrawn (see
    # setting_guest_access_descriptor.go's own comment).
    restricted_dns_enabled      = true
    restricted_dns_servers      = ["1.1.1.1", "8.8.8.8"]
    facebook_enabled            = true
    facebook_app_id             = "acctest-facebook-app-id-9f2b1e"
    facebook_scope_email        = true
    google_enabled              = true
    google_client_id            = "acctest-google-client-id-9f2b1e"
    google_domain               = "example.com"
    google_scope_email          = true
    wechat_enabled              = true
    wechat_app_id               = "acctest-wechat-app-id-9f2b1e"
    wechat_shop_id              = "acctest-wechat-shop-id-9f2b1e"
    authorize_use_sandbox       = true
    ippay_use_sandbox           = true
    merchantwarrior_use_sandbox = true
    paypal_use_sandbox          = true
    quickpay_testmode           = true
    # auth_url is deliberately absent: the controller only stores it when
    # auth is custom (see the Check block's own comment above), which this
    # step's auth = "hotspot" is not.
    custom_ip                   = "203.0.113.5"
    voucher_customized          = true

    # Task 5's 31 portal_customized_* fields. portal_customized_box_radius
    # is deliberately 0: its own constraint's minimum is 0 (unlike
    # box_opacity's 1 and logo_size's 64), so this is the live proof that an
    # explicit 0 reaches the controller rather than being silently elided
    # (see the Check block's own comment above).
    portal_customized                          = true
    portal_customized_authentication_text      = "Please sign in to continue"
    portal_customized_bg_color                 = "#f5f5f5"
    portal_customized_bg_image_enabled         = true
    portal_customized_bg_image_filename        = "acctest-background-9f2b1e.jpg"
    portal_customized_bg_image_tile            = false
    portal_customized_bg_type                  = "image"
    portal_customized_box_color                = "#ffffff"
    portal_customized_box_link_color           = "#0066cc"
    portal_customized_box_opacity              = 90
    portal_customized_box_radius               = 0
    portal_customized_box_text_color           = "#222222"
    portal_customized_button_color             = "#0066cc"
    portal_customized_button_text              = "Continue"
    portal_customized_button_text_color        = "#ffffff"
    portal_customized_languages                = ["en", "zh-CN"]
    portal_customized_link_color               = "#0066cc"
    portal_customized_logo_enabled             = true
    portal_customized_logo_filename            = "acctest-logo-9f2b1e.png"
    portal_customized_logo_position            = "center"
    portal_customized_logo_size                = 96
    portal_customized_success_text             = "You're connected"
    portal_customized_text_color               = "#333333"
    portal_customized_title                    = "Guest Wi-Fi"
    portal_customized_tos                      = "By connecting you agree to acceptable use."
    portal_customized_tos_enabled              = true
    portal_customized_unsplash_author_name     = "Jane Doe"
    portal_customized_unsplash_author_username = "janedoe"
    portal_customized_welcome_text             = "Welcome to our guest network"
    portal_customized_welcome_text_enabled     = true
    portal_customized_welcome_text_position    = "under_logo"
  }
}
`
}

func testAccSettingConfig_guestAccessUpdate() string {
	return `
resource "unifi_setting" "test" {
  guest_access = {
    portal_enabled    = true
    auth              = "none"
    password_enabled  = true
    voucher_enabled   = true
    payment_enabled   = true
    gateway           = "stripe"
    ec_enabled        = false
    redirect_enabled  = true
    redirect_url      = "https://example.com/welcome"
    radius_enabled    = false
  }
}
`
}

// TestAccSettingResource_usw exercises usw's whole surface -- the one
// field the pinned SDK's settings.Usw defines, dhcp_snoop. The write was
// probed live against the pinned controller (2026-09-01): a masked write
// naming usw.dhcp_snoop is accepted, and the read echoes it back.
func TestAccSettingResource_usw(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_usw(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"usw.dhcp_snoop",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// usw has no AfterReceive (an unconditional mirror), so
				// dhcp_snoop reads back a real, concrete bool from the
				// controller; import cannot rehydrate section presence ahead
				// of Read (see settingResource.ImportState's own comment), so
				// that concrete value disagrees with the null the post-import
				// refresh produces -- the same reasoning global_switch's own
				// import step records.
				ImportStateVerifyIgnore: []string{
					"usw.%",
					"usw.dhcp_snoop",
				},
			},
			{
				Config: testAccSettingConfig_uswUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"usw.dhcp_snoop",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_usw() string {
	return `
resource "unifi_setting" "test" {
  usw = {
    dhcp_snoop = true
  }
}
`
}

func testAccSettingConfig_uswUpdate() string {
	return `
resource "unifi_setting" "test" {
  usw = {
    dhcp_snoop = false
  }
}
`
}

// TestAccSettingResource_globalAp exercises the two tx-power-mode enums of
// global_ap's seven exposed attributes. na_tx_power_mode is the one field
// whose masked write is probe-pinned (2026-09-01, value "auto"); the
// update step moves it to another member of the controller's own enum.
// ap_exclusions is not exercised live: like global_switch's
// switch_exclusions (whose own test comment records the controller
// refusing a synthetic MAC with api.err.InvalidDevicesInSwitchExclusions),
// a MAC that names no real, known access point is a write this harness has
// no adopted AP to satisfy. The channel-size and tx-power ints are not
// exercised live either; every field's wire mapping is still covered by
// the mask-pin and conformance tests.
func TestAccSettingResource_globalAp(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_globalAp(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_ap.na_tx_power_mode",
						"auto",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_ap.ng_tx_power_mode",
						"auto",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// global_ap has no AfterReceive (an unconditional mirror), so
				// every attribute reads back a real, concrete value from the
				// controller even when this test never configured it; import
				// cannot rehydrate section presence ahead of Read (see
				// settingResource.ImportState's own comment), so every one of
				// those concrete values disagrees with the null the
				// post-import refresh produces -- the same reasoning
				// global_switch's own import step records.
				ImportStateVerifyIgnore: []string{
					"global_ap.%",
					"global_ap.ap_exclusions.#",
					"global_ap.na_channel_size",
					"global_ap.na_tx_power",
					"global_ap.na_tx_power_mode",
					"global_ap.ng_channel_size",
					"global_ap.ng_tx_power",
					"global_ap.ng_tx_power_mode",
				},
			},
			{
				Config: testAccSettingConfig_globalApUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_ap.na_tx_power_mode",
						"medium",
					),
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"global_ap.ng_tx_power_mode",
						"auto",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_globalAp() string {
	return `
resource "unifi_setting" "test" {
  global_ap = {
    na_tx_power_mode = "auto"
    ng_tx_power_mode = "auto"
  }
}
`
}

func testAccSettingConfig_globalApUpdate() string {
	return `
resource "unifi_setting" "test" {
  global_ap = {
    na_tx_power_mode = "medium"
    ng_tx_power_mode = "auto"
  }
}
`
}

// TestAccSettingResource_connectivity exercises enabled -- the one field
// whose masked write is probe-pinned (2026-09-01) -- across a create and
// an update. The two x_mesh secrets are not modelled at all (see
// setting_connectivity_descriptor.go's own comment); the other scalars'
// wire mapping is covered by the mask-pin and conformance tests.
func TestAccSettingResource_connectivity(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_connectivity(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"connectivity.enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// connectivity has no AfterReceive (an unconditional mirror),
				// so every attribute reads back a real, concrete value from
				// the controller even when this test never configured it;
				// import cannot rehydrate section presence ahead of Read (see
				// settingResource.ImportState's own comment), so every one of
				// those concrete values disagrees with the null the
				// post-import refresh produces -- the same reasoning
				// global_switch's own import step records.
				ImportStateVerifyIgnore: []string{
					"connectivity.%",
					"connectivity.enable_isolated_wlan",
					"connectivity.enabled",
					"connectivity.mlo_mesh_enabled",
					"connectivity.uplink_host",
					"connectivity.uplink_type",
				},
			},
			{
				Config: testAccSettingConfig_connectivityUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"connectivity.enabled",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_connectivity() string {
	return `
resource "unifi_setting" "test" {
  connectivity = {
    enabled = true
  }
}
`
}

func testAccSettingConfig_connectivityUpdate() string {
	return `
resource "unifi_setting" "test" {
  connectivity = {
    enabled = false
  }
}
`
}

// TestAccSettingResource_deviceSupervision exercises
// global_supervision_enabled -- the one field whose masked write is
// probe-pinned (2026-09-01) -- across a create and an update. The three
// bounded seconds fields are not exercised live; their wire mapping is
// covered by the mask-pin and conformance tests, and their
// pattern-rejects-zero handling by the section's own OmitZeroProblems
// test.
func TestAccSettingResource_deviceSupervision(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingConfig_deviceSupervision(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"device_supervision.global_supervision_enabled",
						"true",
					),
				),
			},
			{
				ResourceName:      "unifi_setting.test",
				ImportState:       true,
				ImportStateVerify: true,
				// device_supervision has no AfterReceive (an unconditional
				// mirror), so every attribute reads back a real, concrete
				// value from the controller even when this test never
				// configured it; import cannot rehydrate section presence
				// ahead of Read (see settingResource.ImportState's own
				// comment), so every one of those concrete values disagrees
				// with the null the post-import refresh produces -- the same
				// reasoning global_switch's own import step records.
				ImportStateVerifyIgnore: []string{
					"device_supervision.%",
					"device_supervision.global_supervision_enabled",
					"device_supervision.heartbeat_interval_seconds",
					"device_supervision.power_off_duration_seconds",
					"device_supervision.silence_threshold_seconds",
				},
			},
			{
				Config: testAccSettingConfig_deviceSupervisionUpdate(),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(
						"unifi_setting.test",
						"device_supervision.global_supervision_enabled",
						"false",
					),
				),
			},
		},
	})
}

func testAccSettingConfig_deviceSupervision() string {
	return `
resource "unifi_setting" "test" {
  device_supervision = {
    global_supervision_enabled = true
  }
}
`
}

func testAccSettingConfig_deviceSupervisionUpdate() string {
	return `
resource "unifi_setting" "test" {
  device_supervision = {
    global_supervision_enabled = false
  }
}
`
}

func TestNewSettingResource(t *testing.T) {
	r := NewSettingResource()
	if r == nil {
		t.Fatal("NewSettingResource() returned nil")
	}
	if _, ok := r.(fwresource.ResourceWithImportState); !ok {
		t.Error("expected ResourceWithImportState interface")
	}
}

func Test_settingResource_UpgradeState(t *testing.T) {
	r := &settingResource{}
	ctx := context.Background()
	got := r.UpgradeState(ctx)
	if got == nil {
		t.Fatal("UpgradeState() returned nil")
	}
	if _, ok := got[0]; !ok {
		t.Error("UpgradeState() map should contain version key 0")
	}
}

// TestSettingNtpServersUseStateForUnknown checks that omitted
// Optional+Computed server fields retain their prior values instead of
// repeatedly planning as "known after apply" when the NTP block is configured.
func TestSettingNtpServersUseStateForUnknown(t *testing.T) {
	resp := &fwresource.SchemaResponse{}
	(&settingResource{}).Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	ntp, ok := resp.Schema.Attributes["ntp"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("ntp is not a SingleNestedAttribute")
	}
	for _, key := range []string{"ntp_server_1", "ntp_server_2", "ntp_server_3", "ntp_server_4"} {
		server, ok := ntp.Attributes[key].(schema.StringAttribute)
		if !ok {
			t.Errorf("ntp.%s is not a StringAttribute", key)
			continue
		}
		if !server.Optional || !server.Computed {
			t.Errorf("ntp.%s must remain Optional+Computed", key)
		}
		if len(server.PlanModifiers) == 0 {
			t.Errorf("ntp.%s must use UseStateForUnknown", key)
			continue
		}

		req := planmodifier.StringRequest{
			ConfigValue: types.StringNull(),
			PlanValue:   types.StringUnknown(),
			State: tfsdk.State{
				Raw: tftypes.NewValue(tftypes.String, ""),
			},
			StateValue: types.StringValue(""),
		}
		modified := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		server.PlanModifiers[0].PlanModifyString(context.Background(), req, modified)
		if modified.Diagnostics.HasError() {
			t.Errorf("ntp.%s plan modifier returned errors: %v", key, modified.Diagnostics)
		}
		if modified.PlanValue.IsNull() || modified.PlanValue.IsUnknown() ||
			modified.PlanValue.ValueString() != "" {
			t.Errorf("ntp.%s plan = %v, want prior known empty state", key, modified.PlanValue)
		}
	}
}

// Test_settingResource_mgmtModelToSetting and
// Test_settingResource_mgmtSettingToModel (deleted along with the mappers
// they exercised) pinned three behaviours, each with a surviving owner: a
// plan-null bool field leaves the SDK struct at its Go zero on write --
// resourcekit's own BoolField unit tests cover that generically, and it's
// not mgmt-specific; the read side's plan-conditioned null/reflect-remote
// split is TestMgmtAfterReceive's AutoUpgrade (configured) and
// WifimanEnabled (unconfigured) cases -- boolOrNull is one shared helper
// across all eight bools, so a second field exercising the same branch adds
// no coverage; and the wire name itself is
// TestEverySettingSectionPassesTheConformanceInstruments/mgmt's
// WireNameProblems.

// Test_settingResource_radiusModelToSetting and
// Test_settingResource_radiusSettingToModel (deleted along with the mappers
// they exercised) pinned two behaviours, each with a surviving owner: the
// null-plan-leaves-base-unchanged / non-null-overlay write-side behaviour is
// TestRadiusSettingRoundTrip (setting_radius_descriptor_test.go), driving
// radiusKitSpec's own ToSDK/ToModel instead of the deleted mappers; the
// secret plan-conditioned read is TestRadiusAfterReceiveKeepsThePlansSecretWhenNamed,
// which ports the two radiusSettingToModel subtests exactly.

// TestUsgGeoRoundTrip, TestUsgGeoPreservesUnmanagedFields, TestUsgGeoAbsentSetting
// and Test_settingResource_usgSettingToModel (deleted along with the mappers
// they exercised) moved to setting_usg_descriptor_test.go:
// TestUsgGeoRenamesBlockToActionOnTheWire and TestUsgGeoIsWrittenOnlyWhenConfigured
// (the wire-rename and write-only-when-configured behaviours),
// TestUsgGeoBackendPreservesUnmanagedSubFieldsOnAPartialWrite (the
// read-modify-write merge), TestUsgGeoBackendReadTreatsIPFilteringNilAsZero and
// TestUsgGeoDocumentReadNotFoundLeavesModelUntouched (the absent-usg_geo cases)
// and TestUsgAfterReceiveNullsWhatThePlanDidNotName (the null-plan read-side
// behaviour).

// TestIpsSuppressionAbsentSetting (deleted along with ipsSettingToModel/
// ipsSuppressionConfigured) moved to setting_ips_descriptor_test.go:
// TestIpsSuppressionIsWrittenOnlyWhenConfigured (the configured predicate)
// and TestIpsSuppressionDocumentReadNotFoundYieldsEmptyLists (the
// absent-document read, which now reads back an empty, not null, list --
// see that file's own top comment for why ips_suppression's own tolerance
// differs from usg_geo's).

// Test_settingResource_igmpSnoopingModelToSetting and
// Test_settingResource_igmpSnoopingSettingToModel (deleted along with the
// mappers they exercised) moved to
// setting_igmp_snooping_descriptor_test.go's TestIgmpSnoopingSettingRoundTrip
// and TestIgmpSnoopingSpecReadsEmptyNetworkIDs. The "overlaid onto base"/
// "advanced fields preserved" assertions did not port: see that file's own
// comment for what replaces them.

// Test_settingResource_dohModelToSetting and
// Test_settingResource_dohSettingToModel (deleted along with the mappers
// they exercised) moved to setting_doh_descriptor_test.go's
// TestDohSettingRoundTrip (the state/round-trip assertions),
// TestDohAfterReceiveNullsWhatThePlanDidNotName (the plan-conditioned-null
// case) and TestDohConfiguredEmptyCustomServersReadsBackAsEmptyList (a
// case neither deleted test covered).

// Test_settingResource_ipsSettingToModel (deleted along with
// ipsSettingToModel) is subsumed by TestIpsAfterReceiveNullsWhatThePlanDidNotName
// (setting_ips_descriptor_test.go, the null-plan case) and ordinary
// StringField.ToModel behavior (the non-null-reflects-remote-value case,
// which every kit Field already carries its own tests for).

// TestIgmpSnoopingModelMerge (deleted along with igmpSnoopingModelToSetting/
// igmpSnoopingSettingToModel) pinned the Go-level read-modify-write that
// preserved advanced querier/flood fields across an update. That merge is
// retired, not ported: setting_igmp_snooping_descriptor_test.go's
// TestIgmpSnoopingSpecMasksOnlyEnabled and
// TestIgmpSnoopingBackendUpdateFieldsSendsOnlyTheNamedWiresPlusKey pin its
// replacement -- UpdateSettingFields' field mask, which needs no base read
// at all to leave the other thirteen fields untouched.

// TestAutoSpeedtestSettingRoundTrip moved to
// setting_auto_speedtest_descriptor_test.go: it now drives
// autoSpeedtestKitSpec's own ToSDK/ToModel instead of the deleted
// autoSpeedtestModelToSetting/autoSpeedtestSettingToModel mappers.

// TestSettingBlocksRoundTrip moved to setting_syslog_descriptor_test.go's
// TestSyslogSettingRoundTrip: it now drives syslogKitSpec's own
// ToSDK/ToModel instead of the deleted
// syslogModelToSetting/syslogSettingToModel mappers.

// TestNtpSettingStateNormalization moved to
// setting_ntp_descriptor_test.go's TestNtpSettingRoundTripStateNormalization:
// it now drives ntpKitSpec's own ToSDK/ToModel instead of the deleted
// ntpModelToSetting/ntpSettingToModel mappers.

// mgmt's ssh_password/plan-conditioned-null behaviour, formerly
// TestMgmtNewFields against mgmtModelToSetting/mgmtSettingToModel, is now
// TestMgmtAfterReceive (setting_mgmt_descriptor_test.go) against
// mgmtAfterReceive directly. The one assertion with no equivalent there is
// "read-base field WifimanEnabled was clobbered": that pinned the old
// read-modify-write overlay, which the masked write retires outright --
// UpdateSettingFields' field mask is what now keeps an unmanaged field from
// being clobbered, not a Go-level struct merge, so there is nothing left in
// this package for that assertion to pin.

// TestSyslogOmitsUnsetPorts moved to setting_syslog_descriptor_test.go's
// TestSyslogSpecOmitsAnUnsetPort: it now drives syslogKitSpec's own ToSDK
// instead of the deleted syslogModelToSetting.

// TestLcmOmitsUnsetInts moved to setting_lcm_descriptor_test.go's
// TestLcmSpecOmitsAnUnsetBrightness: it now drives lcmKitSpec's own ToSDK
// instead of the deleted lcmModelToSetting.

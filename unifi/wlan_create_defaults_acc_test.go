package unifi

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
)

// A WLAN created from a minimal configuration must store what the schema's
// defaults have always sent, attribute by attribute: making those defaults
// create-only may not change what a new WLAN gets.
func TestAccWLANFramework_createStoresTheDefaults(t *testing.T) {
	site := testAccDeviceSite()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}

resource "unifi_wlan" "fresh" {
  name          = "tfacc-create-defaults"
  security      = "wpapsk"
  passphrase    = "passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
}
`,
			Check: func(state *terraform.State) error {
				id := state.RootModule().Resources["unifi_wlan.fresh"].Primary.ID
				stored, err := testAccRawDeviceClient(t).GetWLAN(context.Background(), site, id)
				if err != nil {
					return err
				}
				var mismatched []string
				for attribute, held := range map[string]bool{
					"ap_group_mode":        util.OrZero(stored.ApGroupMode) == "all",
					"bss_transition":       !util.OrZero(stored.BssTransition),
					"dtim_mode":            util.OrZero(stored.DTIMMode) == "default",
					"enabled":              util.OrZero(stored.Enabled),
					"enhanced_iot":         !util.OrZero(stored.EnhancedIot),
					"fast_roaming_enabled": !util.OrZero(stored.FastRoamingEnabled),
					"group_rekey":          stored.GroupRekey != nil && *stored.GroupRekey == 3600,
					"hide_ssid":            !util.OrZero(stored.HideSSID),
					"hotspot2conf_enabled": !util.OrZero(stored.Hotspot2ConfEnabled),
					"is_guest":             !util.OrZero(stored.IsGuest),
					"l2_isolation":         !util.OrZero(stored.L2Isolation),
					"mac_filter.enabled":   !util.OrZero(stored.MACFilterEnabled),
					// The nested default applies only inside a configured
					// mac_filter block; with none, the controller stores "".
					"mac_filter.policy":              util.OrZero(stored.MACFilterPolicy) == "",
					"mlo_enabled":                    !util.OrZero(stored.MloEnabled),
					"multicast_enhance":              !util.OrZero(stored.MulticastEnhanceEnabled),
					"nas_identifier_type":            util.OrZero(stored.NasIDentifierType) == "bssid",
					"no2ghz_oui":                     util.OrZero(stored.No2GhzOui),
					"pmf_mode":                       util.OrZero(stored.PMFMode) == "disabled",
					"private_preshared_keys_enabled": !util.OrZero(stored.PrivatePresharedKeysEnabled),
					"proxy_arp":                      !util.OrZero(stored.ProxyArp),
					"radius_mac_auth_enabled":        !util.OrZero(stored.RADIUSMACAuthEnabled),
					"uapsd":                          !util.OrZero(stored.UapsdEnabled),
					"vlan_enabled":                   !util.OrZero(stored.VLANEnabled),
					"wlan_band":                      util.OrZero(stored.WLANBand) == "both",
					"wlan_bands":                     reflect.DeepEqual(stored.WLANBands, []string{"2g", "5g"}),
					"wpa3_enhanced_192":              !util.OrZero(stored.WPA3Enhanced192),
					"wpa3_fast_roaming":              !util.OrZero(stored.WPA3FastRoaming),
					"wpa3_support":                   !util.OrZero(stored.WPA3Support),
					"wpa3_transition":                !util.OrZero(stored.WPA3Transition),
					"wpa_enc":                        util.OrZero(stored.WPAEnc) == "ccmp",
					"wpa_mode":                       util.OrZero(stored.WPAMode) == "wpa2",
				} {
					if !held {
						mismatched = append(mismatched, attribute)
					}
				}
				if len(mismatched) > 0 {
					sort.Strings(mismatched)
					return fmt.Errorf("a new WLAN stored a non-default %v: %+v", mismatched, stored)
				}
				return nil
			},
		}},
	})
}

// Editing an unrelated attribute of a WLAN that leaves the minimum data rates
// and minrate_setting_preference unset must not plan the rates as unknown.
// The controller recomputes them only when that preference changes, and
// nothing here changes it.
//
// mac_filter is configured only so the edit can apply: updating a WLAN
// created without it sends an empty mac_filter_policy, which the controller
// refuses.
func TestAccWLANFramework_unrelatedEditKeepsMinimumRates(t *testing.T) {
	config := func(extra string) string {
		return `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}

resource "unifi_wlan" "fresh" {
  name          = "tfacc-minrate-edit"
  security      = "wpapsk"
  passphrase    = "passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
  mac_filter = {
    policy = "deny"
  }
  ` + extra + `
}
`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("")},
			{
				Config: config("hide_ssid = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("unifi_wlan.fresh", plancheck.ResourceActionUpdate),
						expectPlannedKnown("unifi_wlan.fresh",
							"minimum_data_rate_2g_kbps", "minimum_data_rate_5g_kbps"),
					},
				},
			},
		},
	})
}

// expectPlannedKnown fails when the plan leaves any named top-level attribute
// of the resource unknown.
func expectPlannedKnown(address string, attributes ...string) plancheck.PlanCheck {
	return plannedKnown{address: address, attributes: attributes}
}

type plannedKnown struct {
	address    string
	attributes []string
}

func (c plannedKnown) CheckPlan(
	_ context.Context,
	req plancheck.CheckPlanRequest,
	resp *plancheck.CheckPlanResponse,
) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != c.address {
			continue
		}
		unknown, _ := rc.Change.AfterUnknown.(map[string]any)
		var planned []string
		for _, attribute := range c.attributes {
			if v, ok := unknown[attribute].(bool); ok && v {
				planned = append(planned, attribute)
			}
		}
		if len(planned) > 0 {
			resp.Error = fmt.Errorf("%s plans %v as known after apply", c.address, planned)
		}
		return
	}
	resp.Error = fmt.Errorf("%s is not in the plan", c.address)
}

// Editing a WLAN that was created with no mac_filter block must apply and
// leave the controller's MAC filter policy alone. The controller stores ""
// for a WLAN created that way, which its own allow|deny validator refuses on
// a write, so an update that sends the stored value back fails with
// api.err.InvalidValue. The last step is the other direction: a policy the
// practitioner does configure must still reach the controller.
func TestAccWLANFramework_unrelatedEditKeepsMacFilterPolicy(t *testing.T) {
	site := testAccDeviceSite()
	const prerequisites = `
data "unifi_client_qos_rate" "default" {
  name = "Default"
}

data "unifi_network" "default" {
  name = "Default"
}
`
	wlan := func(extra string) string {
		return prerequisites + `
resource "unifi_wlan" "edited" {
  name          = "tfacc-mac-filter-edit"
  security      = "wpapsk"
  passphrase    = "passphrase"
  user_group_id = data.unifi_client_qos_rate.default.id
  network_id    = data.unifi_network.default.id
` + extra + `}
`
	}
	var created string
	stored := func(check func(policy string, hidden bool) error) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			id := state.RootModule().Resources["unifi_wlan.edited"].Primary.ID
			wlan, err := testAccRawDeviceClient(t).GetWLAN(context.Background(), site, id)
			if err != nil {
				return err
			}
			return check(util.OrZero(wlan.MACFilterPolicy), util.OrZero(wlan.HideSSID))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: wlan(""),
				Check: stored(func(policy string, _ bool) error {
					created = policy
					return nil
				}),
			},
			{
				Config: wlan("  hide_ssid     = true\n"),
				Check: stored(func(policy string, hidden bool) error {
					if !hidden {
						return fmt.Errorf("hide_ssid was not applied")
					}
					if policy != created {
						return fmt.Errorf("mac_filter_policy = %q after an unrelated edit, want %q as created", policy, created)
					}
					return nil
				}),
			},
			{
				Config: wlan("  hide_ssid     = true\n  mac_filter    = { policy = \"allow\" }\n"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("unifi_wlan.edited", "mac_filter.policy", "allow"),
					stored(func(policy string, _ bool) error {
						if policy != "allow" {
							return fmt.Errorf("mac_filter_policy = %q, want the configured \"allow\"", policy)
						}
						return nil
					}),
				),
			},
		},
	})
}

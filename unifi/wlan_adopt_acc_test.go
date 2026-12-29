package unifi

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// wlanPrerequisites finds the default network, client group and AP group a
// WLAN create names.
func wlanPrerequisites(t *testing.T, client *unifi.ApiClient, site string) (networkID, groupID, apGroupID string) {
	t.Helper()
	ctx := context.Background()
	networks, err := client.ListNetwork(ctx, site)
	if err != nil {
		t.Fatalf("listing networks: %v", err)
	}
	for _, n := range networks {
		if util.OrZero(n.Purpose) == unifi.PurposeCorporate && n.Name != nil && *n.Name == "Default" {
			networkID = n.ID
		}
	}
	groups, err := client.ListClientGroup(ctx, site)
	if err != nil {
		t.Fatalf("listing client groups: %v", err)
	}
	for _, g := range groups {
		if util.OrZero(g.Name) == "Default" {
			groupID = g.ID
		}
	}
	apGroups, err := client.ListAPGroup(ctx, site)
	if err != nil {
		t.Fatalf("listing AP groups: %v", err)
	}
	if len(apGroups) > 0 {
		apGroupID = apGroups[0].ID
	}
	if networkID == "" || groupID == "" || apGroupID == "" {
		t.Fatalf("missing prerequisite: network %q, client group %q, AP group %q", networkID, groupID, apGroupID)
	}
	return networkID, groupID, apGroupID
}

// Adopting a WLAN must plan nothing and leave the controller as it was. The
// WLAN is created outside Terraform with a value away from the create-time
// default on every swept attribute the controller will hold, then imported
// with a configuration that states only what a WLAN configuration must. That
// includes the passphrase, which the import reads.
//
// Not covered, because the controller does not keep a non-default value for
// them on this WLAN (each depends on other settings or radios): ap_group_mode,
// bss_transition, fast_roaming_enabled, group_rekey, pmf_mode, proxy_arp,
// wpa3_fast_roaming, wpa3_support and wpa3_transition.
func TestAccWLANFramework_adoptPlansNothing(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test; set TF_ACC to run it")
	}
	preCheck(t)
	site := testAccDeviceSite()
	client := testAccRawDeviceClient(t)
	networkID, groupID, apGroupID := wlanPrerequisites(t, client, site)
	created, err := client.CreateWLAN(context.Background(), site, &unifi.WLAN{
		Name:        new("tfacc-adopt-wlan"),
		Security:    new("wpapsk"),
		Passphrase:  new("passphrase"),
		NetworkID:   new(networkID),
		UserGroupID: new(groupID),
		ApGroupIDs:  []string{apGroupID},
		// Each of these is away from the schema's create-time default.
		Enabled:                 new(false),
		EnhancedIot:             new(true),
		HideSSID:                new(true),
		IsGuest:                 new(true),
		L2Isolation:             new(true),
		MACFilterEnabled:        new(true),
		MACFilterPolicy:         new("allow"),
		MACFilterList:           []string{"00:11:22:33:44:55"},
		MulticastEnhanceEnabled: new(true),
		NasIDentifierType:       new("ap_mac"),
		No2GhzOui:               new(false),
		UapsdEnabled:            new(true),
		WLANBand:                new("2g"),
		WLANBands:               []string{"2g"},
		WPAEnc:                  new("gcmp"),
		WPAMode:                 new("auto"),
	})
	if err != nil {
		t.Fatalf("creating the WLAN outside Terraform: %v", err)
	}
	t.Cleanup(func() { _ = client.DeleteWLAN(context.Background(), site, created.ID) })
	before, err := client.GetWLAN(context.Background(), site, created.ID)
	if err != nil {
		t.Fatalf("reading the WLAN back: %v", err)
	}
	for attribute, held := range map[string]bool{
		"enabled":             !util.OrZero(before.Enabled),
		"enhanced_iot":        util.OrZero(before.EnhancedIot),
		"hide_ssid":           util.OrZero(before.HideSSID),
		"is_guest":            util.OrZero(before.IsGuest),
		"l2_isolation":        util.OrZero(before.L2Isolation),
		"mac_filter.enabled":  util.OrZero(before.MACFilterEnabled),
		"mac_filter.policy":   util.OrZero(before.MACFilterPolicy) == "allow",
		"multicast_enhance":   util.OrZero(before.MulticastEnhanceEnabled),
		"nas_identifier_type": util.OrZero(before.NasIDentifierType) == "ap_mac",
		"no2ghz_oui":          !util.OrZero(before.No2GhzOui),
		"uapsd":               util.OrZero(before.UapsdEnabled),
		"wlan_band":           util.OrZero(before.WLANBand) == "2g",
		"wlan_bands":          reflect.DeepEqual(before.WLANBands, []string{"2g"}),
		"wpa_enc":             util.OrZero(before.WPAEnc) == "gcmp",
		"wpa_mode":            util.OrZero(before.WPAMode) == "auto",
	} {
		if !held {
			t.Errorf("the controller did not keep the non-default %s; the test cannot cover it", attribute)
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
import {
  to = unifi_wlan.adopted
  id = %q
}

resource "unifi_wlan" "adopted" {
  name          = "tfacc-adopt-wlan"
  security      = "wpapsk"
  passphrase    = "passphrase"
  network_id    = %q
  user_group_id = %q
  ap_group_ids  = [%q]
  mac_filter = {
    enabled = true
    policy  = "allow"
    list    = ["00:11:22:33:44:55"]
  }
}
`, created.ID, networkID, groupID, apGroupID),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("unifi_wlan.adopted", plancheck.ResourceActionNoop),
				},
			},
			Check: func(*terraform.State) error {
				after, err := client.GetWLAN(context.Background(), site, created.ID)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, after) {
					return fmt.Errorf("adopting the WLAN changed it on the controller:\nbefore %+v\nafter  %+v", before, after)
				}
				return nil
			},
		}},
	})
}

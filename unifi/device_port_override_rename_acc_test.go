package unifi

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/acctestenv"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	"oddparts.dev/go-unifi/unifi"
)

// testPort is one declared port_override block; an empty member is left out.
type testPort struct {
	index                          int64
	name, profile, native, forward string
	poe                            string
}

// TestAccDeviceFramework_portOverrideRenameMixedPorts renames a native-network
// port and profile ports in one apply, then adds, edits and removes blocks.
// Every step also requires an empty plan after its apply.
func TestAccDeviceFramework_portOverrideRenameMixedPorts(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	preCheck(t)
	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	// Made outside Terraform so they can outlive the ports that use them.
	network, err := client.CreateNetwork(ctx, site, &unifi.Network{
		Name: util.Ptr("tfacc-po-native"), Purpose: new(unifi.PurposeVLANOnly),
		VLAN: ptrInt64(3907), VLANEnabled: new(true),
	})
	if err != nil {
		t.Fatalf("create the native network: %v", err)
	}
	t.Cleanup(func() {
		if err := client.DeleteNetwork(ctx, site, network.ID, "tfacc-po-native"); err != nil {
			t.Errorf("delete the network: %v", err)
		}
	})
	var profiles []string
	for _, name := range []string{"tfacc-po-a", "tfacc-po-b"} {
		profile, err := client.CreatePortProfile(ctx, site, &unifi.PortProfile{Name: new(name)})
		if err != nil {
			t.Fatalf("create port profile %s: %v", name, err)
		}
		profiles = append(profiles, profile.ID)
		t.Cleanup(func() {
			if err := client.DeletePortProfile(ctx, site, profile.ID); err != nil {
				t.Errorf("delete the port profile: %v", err)
			}
		})
	}
	// Registered last so it runs first, releasing the network and profiles.
	t.Cleanup(func() {
		device, err := client.GetDeviceByMAC(ctx, site, mac)
		if err == nil {
			_, err = client.UpdateDeviceFields(ctx, site, &unifi.Device{
				// Network 11 keeps the entries after an empty list; one bare entry replaces them.
				ID: device.ID, MAC: device.MAC,
				PortOverrides: []unifi.DevicePortOverrides{{PortIDX: ptrInt64(1)}},
			}, "port_overrides")
		}
		if err != nil {
			t.Errorf("clear the port overrides: %v", err)
		}
	})

	a, b := profiles[0], profiles[1]
	ports := func(label, lastProfile string) []testPort {
		return []testPort{
			{index: 1, name: label + " work", native: network.ID, forward: "customize"},
			{index: 2, name: label + " trunk", profile: a},
			{index: 3, name: label + " trunk", profile: a},
			{index: 4, name: label + " trunk", profile: lastProfile},
		}
	}
	step := func(want []testPort) resource.TestStep {
		return resource.TestStep{
			Config: testAccDevicePortsConfig(mac, want),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("unifi_device.test", "port_override.#",
					fmt.Sprint(len(want))),
				func(*terraform.State) error {
					device, err := client.GetDeviceByMAC(ctx, site, mac)
					if err != nil {
						return err
					}
					stored := indexOverrides(device.PortOverrides)
					var wrong []string
					for _, p := range want {
						got := stored[p.index]
						if util.OrZero(got.Name) != p.name ||
							(p.profile != "" && util.OrZero(got.PortProfileID) != p.profile) ||
							(p.native != "" && util.OrZero(got.NATiveNetworkID) != p.native) ||
							(p.poe != "" && util.OrZero(got.PoeMode) != p.poe) {
							wrong = append(wrong, fmt.Sprintf(
								"port %d stored name=%q profile=%q native=%q poe=%q, want %+v",
								p.index, util.OrZero(got.Name), util.OrZero(got.PortProfileID), util.OrZero(got.NATiveNetworkID), util.OrZero(got.PoeMode), p))
						}
					}
					if wrong != nil {
						return fmt.Errorf("%s", strings.Join(wrong, "\n"))
					}
					return nil
				},
			),
		}
	}

	edited := ports("third", b)
	added := append(ports("third", b), testPort{index: 5, name: "added", profile: a})
	added[1].poe = "off"
	trimmed := ports("third", b)[:3]

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			step(ports("first", a)),
			// The reported apply: every port renamed, port 4 also re-profiled.
			step(ports("second", b)),
			step(ports("fourth", a)),
			step(edited),
			step(added),
			step(trimmed),
			step(nil),
		},
	})
}

func testAccDevicePortsConfig(mac string, ports []testPort) string {
	var blocks strings.Builder
	for _, p := range ports {
		fmt.Fprintf(&blocks, "\tport_override {\n\t\tindex = %d\n", p.index)
		for _, member := range [][2]string{
			{"name", p.name},
			{"port_profile_id", p.profile},
			{"native_networkconf_id", p.native},
			{"forward", p.forward},
			{"poe_mode", p.poe},
		} {
			if member[1] != "" {
				fmt.Fprintf(&blocks, "\t\t%s = %q\n", member[0], member[1])
			}
		}
		blocks.WriteString("\t}\n")
	}
	return fmt.Sprintf(`
resource "unifi_device" "test" {
	mac  = %q
	name = "Test Device"
	allow_adoption = true
	forget_on_destroy = false
%s}
`, mac, blocks.String())
}

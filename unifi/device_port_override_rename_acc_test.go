package unifi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-nettypes/hwtypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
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
	testAccRestoreDevice(t, client, site, mac, "port_overrides")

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
					for index, port := range stored {
						if util.OrZero(port.Name) != "" &&
							!slices.ContainsFunc(want, func(p testPort) bool { return p.index == index }) {
							wrong = append(wrong, fmt.Sprintf("port %d has no block and is still named %q", index, *port.Name))
						}
					}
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

// testAccRestoreDevice puts the device's name and the given lists back as they
// are now when the test ends. It adopts the device first: before that the
// controller gives it no id.
func testAccRestoreDevice(t *testing.T, client *unifi.ApiClient, site, mac string, lists ...string) {
	t.Helper()
	ctx := context.Background()
	id, err := deviceAdopt(ctx, client, site, &deviceKitModel{
		MAC: hwtypes.NewMACAddressValue(mac), AllowAdoption: types.BoolValue(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	find := func() (jsonObject, error) {
		return storedV1(ctx, client, "api/s/"+url.PathEscape(site)+"/stat/device", id)
	}
	before, err := find()
	if err != nil {
		t.Fatalf("read the device's settings to restore them later: %v", err)
	}
	body := jsonObject{}
	if name, ok := before["name"]; ok {
		body["name"] = name
	}
	for _, list := range lists {
		stored, _ := before[list].([]any)
		if len(stored) == 0 && list == "port_overrides" {
			// Network 11 keeps the entries after an empty list; one bare entry replaces them.
			stored = []any{jsonObject{"port_idx": 1}}
		}
		body[list] = append([]any{}, stored...)
	}
	t.Cleanup(func() {
		if err := client.Do(ctx, http.MethodPut,
			fmt.Sprintf("api/s/%s/rest/device/%s", url.PathEscape(site), id), body, nil); err != nil {
			t.Errorf("restore the device's settings: %v", err)
		}
	})
}

// TestAccDeviceFramework_portOverrideRemoval loses an override outside
// Terraform, then removes the blocks one by one. A port that no block ever
// named keeps its override throughout.
func TestAccDeviceFramework_portOverrideRemoval(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	preCheck(t)
	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()
	patchPorts := func(entries []unifi.DevicePortOverridesPatch, remove []int64) {
		t.Helper()
		device, err := client.GetDeviceByMAC(ctx, site, mac)
		if err == nil {
			_, err = client.PatchDevicePorts(ctx, site, device.ID, entries, remove)
		}
		if err != nil {
			t.Fatalf("change the port overrides outside Terraform: %v", err)
		}
	}
	const foreign = 6
	testAccRestoreDevice(t, client, site, mac, "port_overrides")

	names := func(want map[int64]string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			// PortOverrides updates on the controller immediately, while PortTable
			// reflects the device's next inform cycle after the config push.
			deadline := time.Now().Add(20 * time.Second)
			for {
				device, err := client.GetDeviceByMAC(ctx, site, mac)
				if err != nil {
					return err
				}
				stored := indexOverrides(device.PortOverrides)
				for index := range int64(foreign + 1) {
					if got := util.OrZero(stored[index].Name); got != want[index] {
						return fmt.Errorf("port %d is named %q, want %q", index, got, want[index])
					}
				}
				var portErr error
				for _, port := range device.PortTable {
					if index := util.OrZero(port.PortIdx); want[index] == "" &&
						(strings.HasPrefix(util.OrZero(port.Name), "tfacc-") || util.OrZero(port.PoeMode) == "off") {
						portErr = fmt.Errorf("port %d without an override still runs as %q with PoE %q",
							index, util.OrZero(port.Name), util.OrZero(port.PoeMode))
						break
					}
				}
				if portErr == nil || time.Now().After(deadline) {
					return portErr
				}
				time.Sleep(500 * time.Millisecond)
			}
		}
	}
	one := testPort{index: 1, name: "tfacc-one"}
	two := testPort{index: 2, name: "tfacc-two", poe: "off"}
	both := testAccDevicePortsConfig(mac, []testPort{one, two})
	bothStored := names(map[int64]string{1: one.name, 2: two.name, foreign: "tfacc-foreign"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: both, Check: names(map[int64]string{1: one.name, 2: two.name})},
			{
				PreConfig: func() {
					patchPorts([]unifi.DevicePortOverridesPatch{
						{PortIDX: unifi.Set[int64](foreign), Name: unifi.Set("tfacc-foreign")},
					}, []int64{two.index})
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
			},
			{Config: both, Check: bothStored},
			{
				Config: testAccDevicePortsConfig(mac, []testPort{one}),
				Check:  names(map[int64]string{1: one.name, foreign: "tfacc-foreign"}),
			},
			{
				Config: testAccDevicePortsConfig(mac, nil),
				Check:  names(map[int64]string{foreign: "tfacc-foreign"}),
			},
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

// Before the adoption a device has no id to read its settings by.
func TestRestoreDeviceAdoptsIt(t *testing.T) {
	collections := deviceUnadopted()
	devices, commands := collections[0], collections[1]
	devices.docs[0]["name"] = "as found"
	delete(devices.docs[0], "_id")
	adopt := commands.store
	commands.store = func(body map[string]any) {
		adopt(body)
		devices.docs[0]["_id"] = deviceID
	}
	client := lookupClient(t, collections...).ApiClient
	t.Run("a test which renames it", func(t *testing.T) {
		testAccRestoreDevice(t, client, "default", deviceMAC, "port_overrides")
		devices.docs[0]["name"] = "renamed"
	})
	if name := devices.docs[0]["name"]; name != "as found" {
		t.Errorf("the device is named %v, want its first name back", name)
	}
}

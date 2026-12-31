package unifi

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/go-unifi/unifi"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// TestAccDeviceFramework_portTaggedNetworks changes a port's list, edits it behind
// Terraform and adds a network; each apply ends in an empty plan.
func TestAccDeviceFramework_portTaggedNetworks(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccDeviceMAC)
	if mac == "" {
		t.Skipf("%s not set; skipping device acceptance test", acctestenv.EnvAccDeviceMAC)
	}
	preCheck(t)
	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()

	// Made outside Terraform so that one can appear between two applies.
	ids := map[string]string{}
	addNetwork := func(name string, vlan int64) {
		t.Helper()
		network, err := client.CreateNetwork(ctx, site, &unifi.Network{
			Name: util.Ptr("tfacc-tag-" + name), Purpose: new(unifi.PurposeVLANOnly),
			VLAN: ptrInt64(vlan), VLANEnabled: new(true),
		})
		if err != nil {
			t.Fatalf("create network %s: %v", name, err)
		}
		ids[name] = network.ID
		t.Cleanup(func() {
			if err := client.DeleteNetwork(ctx, site, network.ID, "tfacc-tag-"+name); err != nil {
				t.Errorf("delete network %s: %v", name, err)
			}
		})
		// Registered after the network so it runs first and releases it.
		testAccRestoreDevice(t, client, site, mac, "port_overrides")
	}
	addNetwork("a", 3911)
	addNetwork("b", 3912)

	config := func(ports ...string) string {
		var blocks strings.Builder
		for _, port := range ports {
			fmt.Fprintf(&blocks, "  port_override {\n%s\n  }\n", port)
		}
		return fmt.Sprintf(`
resource "unifi_device" "test" {
  mac               = %q
  forget_on_destroy = false
%s}
`, mac, blocks.String())
	}
	tagged := func(index int, names ...string) string {
		list := make([]string, len(names))
		for i, name := range names {
			list[i] = fmt.Sprintf("%q", ids[name])
		}
		return fmt.Sprintf("    index = %d\n    tagged_networkconf_ids = [%s]", index, strings.Join(list, ", "))
	}
	// stored checks the controller's mode, forward and which of the test's
	// networks it leaves out.
	stored := func(index int64, mode, forward string, leftOut ...string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			device, err := client.GetDeviceByMAC(ctx, site, mac)
			if err != nil {
				return err
			}
			port := indexOverrides(device.PortOverrides)[index]
			var got []string
			for name, id := range ids {
				if slices.Contains(port.ExcludedNetworkIDs, id) {
					got = append(got, name)
				}
			}
			slices.Sort(got)
			if util.OrZero(port.TaggedVLANMgmt) != mode || util.OrZero(port.Forward) != forward ||
				!slices.Equal(got, leftOut) {
				return fmt.Errorf("port %d stored mode=%q forward=%q leaving out %v, want %q, %q, %v",
					index, util.OrZero(port.TaggedVLANMgmt), util.OrZero(port.Forward), got, mode, forward, leftOut)
			}
			return nil
		}
	}
	allowAll := func() {
		t.Helper()
		device, err := client.GetDeviceByMAC(ctx, site, mac)
		if err == nil {
			_, err = client.PatchDevicePorts(ctx, site, device.ID, []unifi.DevicePortOverridesPatch{{
				PortIDX: unifi.Set[int64](1), TaggedVLANMgmt: unifi.Set("auto"), Forward: unifi.Set("all"),
			}}, nil)
		}
		if err != nil {
			t.Fatalf("change the port outside Terraform: %v", err)
		}
	}

	onlyA := config(tagged(1, "a"))
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: onlyA, Check: stored(1, "custom", "customize", "b")},
			{Config: config(tagged(1, "a", "b")), Check: stored(1, "custom", "customize")},
			{Config: config(tagged(1)), Check: stored(1, "block_all", "native")},
			{Config: onlyA, Check: stored(1, "custom", "customize", "b")},
			{PreConfig: allowAll, RefreshState: true, ExpectNonEmptyPlan: true},
			{Config: onlyA, Check: stored(1, "custom", "customize", "b")},
			{PreConfig: func() { addNetwork("c", 3913) }, RefreshState: true, ExpectNonEmptyPlan: true},
			{Config: onlyA, Check: stored(1, "custom", "customize", "b", "c")},
			// A native network is carried untagged, so it is not left out either.
			{
				Config: config(tagged(1, "a"), tagged(2, "b")+fmt.Sprintf("\n    native_networkconf_id = %q", ids["a"])),
				Check:  stored(2, "custom", "customize", "c"),
			},
			// Removing the list leaves the port as it is.
			{Config: config("    index = 1\n    name = \"tfacc-tag\""), Check: stored(1, "custom", "customize", "b", "c")},
		},
	})
}

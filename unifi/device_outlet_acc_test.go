package unifi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"oddparts.dev/terraform-provider-unifi/internal/acctestenv"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// The restored consoles have no PDU, but their switch stores outlets as sent.
func TestAccDeviceFramework_outletOverrides(t *testing.T) {
	mac := os.Getenv(acctestenv.EnvAccPDUMAC)
	if mac == "" {
		mac = os.Getenv(acctestenv.EnvAccDeviceMAC)
	}
	if mac == "" {
		t.Skipf("neither %s nor %s is set", acctestenv.EnvAccPDUMAC, acctestenv.EnvAccDeviceMAC)
	}
	preCheck(t)
	client := testAccRawDeviceClient(t)
	site := testAccDeviceSite()
	ctx := context.Background()
	store := func(outlets ...map[string]any) {
		t.Helper()
		device, err := client.GetDeviceByMAC(ctx, site, mac)
		if err == nil {
			err = client.Do(ctx, http.MethodPut, "api/s/"+url.PathEscape(site)+"/rest/device/"+device.ID,
				map[string]any{"outlet_overrides": outlets}, nil)
		}
		if err != nil {
			t.Fatalf("change the outlets outside Terraform: %v", err)
		}
	}
	store(map[string]any{"index": 6, "name": "tfacc-foreign", "relay_state": false})
	t.Cleanup(func() { store([]map[string]any{}...) })

	// A PDU refills a reset outlet at its next report, so wait for longer.
	settled := func(name string, off bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			time.Sleep(30 * time.Second)
			device, err := client.GetDeviceByMAC(ctx, site, mac)
			if err != nil {
				return err
			}
			got := map[int64]string{}
			for _, outlet := range device.OutletOverrides {
				got[util.OrZero(outlet.Index)] = fmt.Sprintf("%q off=%t",
					util.OrZero(outlet.Name), outlet.RelayState != nil && !*outlet.RelayState)
			}
			if want := `"tfacc-foreign" off=true`; got[6] != want {
				return fmt.Errorf("the outlet no configuration names is %s, want %s", got[6], want)
			}
			if want := fmt.Sprintf("%q off=%t", name, off); got[5] != want && (name != "" || got[5] != "") {
				return fmt.Errorf("outlet 5 is %s, want %s", got[5], want)
			}
			return nil
		}
	}
	config := func(outlets string) string {
		return fmt.Sprintf(`
resource "unifi_device" "test" {
  mac               = %q
  forget_on_destroy = false
  %s
}
`, mac, outlets)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`outlet_overrides = [{ index = 5, name = "tfacc-five", relay_state = false }]`),
				Check:  settled("tfacc-five", true),
			},
			{Config: config(""), Check: settled("", false)},
		},
	})
}

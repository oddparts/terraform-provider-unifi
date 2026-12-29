package unifi

import (
	"slices"
	"testing"

	"github.com/ubiquiti-community/terraform-provider-unifi/internal/metatest"
	ui "oddparts.dev/go-unifi/unifi"
)

func TestWANCreateSendsALoadBalanceTypeOnlyWhereRequired(t *testing.T) {
	for _, tt := range []struct {
		version string
		set     string
		want    any // nil: the key is absent
	}{
		{"11.1.61", "", wanProviderLoadBalanceType},
		{"11.1.61", "weighted", "weighted"},
		{"10.6.109", "", nil},
		{"10.6.109", "weighted", "weighted"},
	} {
		t.Run(tt.version+" "+tt.set, func(t *testing.T) {
			p := wanPatch{Purpose: ui.Set(ui.PurposeWAN)}
			if tt.set != "" {
				p.WANLoadBalanceType = ui.Set(tt.set)
			}
			body, err := wanCreateBody(&p, tt.version)
			if err != nil {
				t.Fatal(err)
			}
			if got := body["wan_load_balance_type"]; got != tt.want {
				t.Errorf("wan_load_balance_type = %v, want %v", got, tt.want)
			}
			if _, sent := body["wan_load_balance_weight"]; sent {
				t.Error("wan_load_balance_weight sent; the provider's choice carries no weight")
			}
			if _, set := p.WANLoadBalanceType.Get(); set != (tt.set != "") {
				t.Error("the patch was changed, so adopting a WAN would overwrite its type")
			}
		})
	}
}

// The provider's choice has to be a value the controller's definitions accept.
func TestWANProviderLoadBalanceTypeIsAControllerValue(t *testing.T) {
	values := metatest.Constraints("unifi")["Network"]["wan_load_balance_type"].Values
	if !slices.Contains(values, wanProviderLoadBalanceType) {
		t.Fatalf("%q is not among the controller's values %v",
			wanProviderLoadBalanceType, values)
	}
}

func TestWANRequiresLoadBalanceTypeFollowsTheRelease(t *testing.T) {
	for version, want := range map[string]bool{"10.6.109": false, "11.1.61": true} {
		if got := wanRequiresLoadBalanceType(version); got != want {
			t.Errorf("wanRequiresLoadBalanceType(%q) = %t, want %t", version, got, want)
		}
	}
}

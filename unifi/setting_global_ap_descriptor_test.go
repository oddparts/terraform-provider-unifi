package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/metatest"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
)

// TestGlobalApOmitsAZeroTheControllerRejects is global_ap's own local
// version of the OmitZeroProblems census, the same shape
// TestNetflowOmitsAZeroTheControllerRejects records: unifi_setting is not
// walked by TestEveryKitSurfaceOmitsAZeroTheControllerRejects
// (omit_zero_census_test.go), which only reaches resources implementing
// OmitZeroProblems() directly -- settingResource does not -- so this
// section gates its own four Int64PtrFields against
// go-unifi's constraints by hand.
func TestGlobalApOmitsAZeroTheControllerRejects(t *testing.T) {
	constraints := metatest.Constraints("unifi/settings")["SettingGlobalAp"]
	for _, problem := range resourcekit.OmitZeroProblems(globalApKitSpec(), constraints, nil) {
		t.Error(problem)
	}
}

// TestGlobalApNestedSchemaHasExactlyItsAttributes guards
// globalApNestedSchema's type assertion against a generator regression:
// "global_ap" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestGlobalApNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["global_ap"]; !ok {
		t.Fatal(`the generated setting schema has no "global_ap" attribute`)
	}
	nested := globalApNestedSchema(ctx)
	if len(nested.Attributes) != 7 {
		t.Errorf("global_ap has %d attribute(s), want 7; update globalApKitSpec and this count together",
			len(nested.Attributes))
	}
}

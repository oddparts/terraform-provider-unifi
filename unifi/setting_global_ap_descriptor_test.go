package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestGlobalApOmitsAZeroTheControllerRejects is global_ap's own local
// version of the OmitZeroProblems census, the same shape
// TestNetflowOmitsAZeroTheControllerRejects records: unifi_setting is not
// walked by TestEveryKitSurfaceOmitsAZeroTheControllerRejects
// (omit_zero_census_test.go), which only reaches resources implementing
// OmitZeroProblems() directly -- settingResource does not -- so this
// section gates its own four Int64PtrFields against
// settings.FieldConstraints by hand.
func TestGlobalApOmitsAZeroTheControllerRejects(t *testing.T) {
	constraints := make(map[string]ui.FieldConstraint, len(settings.FieldConstraints["SettingGlobalAp"]))
	for wire, constraint := range settings.FieldConstraints["SettingGlobalAp"] {
		constraints[wire] = ui.FieldConstraint(constraint)
	}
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

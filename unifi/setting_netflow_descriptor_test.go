package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestNetflowOmitsAZeroTheControllerRejects is netflow's own local version
// of the OmitZeroProblems census: unifi_setting is not walked by
// TestEveryKitSurfaceOmitsAZeroTheControllerRejects
// (omit_zero_census_test.go), which only reaches resources implementing
// OmitZeroProblems() directly -- settingResource does not -- so this section
// gates its own six Int64PtrFields against settings.FieldConstraints by
// hand, the same shape that census gates every other kit surface's,
// following this dispatch's own report requirement to check each nullable
// integer's pattern for a rejected zero. settings.FieldConstraint and
// unifi.FieldConstraint are structurally identical (both generated from the
// same capture, one per package) -- see cmd/sdk-bootstrap/constraints.go's
// own sdkConstraints, which converts the same way -- so a plain per-entry
// conversion is enough to hand OmitZeroProblems the map shape it expects.
func TestNetflowOmitsAZeroTheControllerRejects(t *testing.T) {
	constraints := make(map[string]ui.FieldConstraint, len(settings.FieldConstraints["SettingNetflow"]))
	for wire, constraint := range settings.FieldConstraints["SettingNetflow"] {
		constraints[wire] = ui.FieldConstraint(constraint)
	}
	for _, problem := range resourcekit.OmitZeroProblems(netflowKitSpec(), constraints, nil) {
		t.Error(problem)
	}
}

// TestNetflowNestedSchemaHasExactlyItsAttributes guards
// netflowNestedSchema's type assertion against a generator regression:
// "netflow" moving off SingleNestedAttribute would panic every conformance
// test above instead of naming the actual problem, so this pins the shape
// ahead of that.
func TestNetflowNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["netflow"]; !ok {
		t.Fatal(`the generated setting schema has no "netflow" attribute`)
	}
	nested := netflowNestedSchema(ctx)
	if len(nested.Attributes) != 11 {
		t.Errorf("netflow has %d attribute(s), want 11; update netflowKitSpec and this count together",
			len(nested.Attributes))
	}
}

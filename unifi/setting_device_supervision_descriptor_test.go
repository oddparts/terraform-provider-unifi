package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestDeviceSupervisionOmitsAZeroTheControllerRejects is
// device_supervision's own local version of the OmitZeroProblems census,
// the same shape TestNetflowOmitsAZeroTheControllerRejects records:
// unifi_setting is not walked by
// TestEveryKitSurfaceOmitsAZeroTheControllerRejects
// (omit_zero_census_test.go), which only reaches resources implementing
// OmitZeroProblems() directly -- settingResource does not -- so this
// section gates its own three Int64PtrFields against
// settings.FieldConstraints by hand.
func TestDeviceSupervisionOmitsAZeroTheControllerRejects(t *testing.T) {
	constraints := make(map[string]ui.FieldConstraint, len(settings.FieldConstraints["SettingDeviceSupervision"]))
	for wire, constraint := range settings.FieldConstraints["SettingDeviceSupervision"] {
		constraints[wire] = ui.FieldConstraint(constraint)
	}
	for _, problem := range resourcekit.OmitZeroProblems(deviceSupervisionKitSpec(), constraints, nil) {
		t.Error(problem)
	}
}

// TestDeviceSupervisionNestedSchemaHasExactlyItsAttributes guards
// deviceSupervisionNestedSchema's type assertion against a generator
// regression: "device_supervision" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual problem,
// so this pins the shape ahead of that.
func TestDeviceSupervisionNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["device_supervision"]; !ok {
		t.Fatal(`the generated setting schema has no "device_supervision" attribute`)
	}
	nested := deviceSupervisionNestedSchema(ctx)
	if len(nested.Attributes) != 4 {
		t.Errorf("device_supervision has %d attribute(s), want 4; update deviceSupervisionKitSpec and this count together",
			len(nested.Attributes))
	}
}

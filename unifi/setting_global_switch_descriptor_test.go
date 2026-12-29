package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestGlobalSwitchNestedSchemaHasExactlyItsAttributes guards
// globalSwitchNestedSchema's type assertion against a generator regression:
// "global_switch" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestGlobalSwitchNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["global_switch"]; !ok {
		t.Fatal(`the generated setting schema has no "global_switch" attribute`)
	}
	nested := globalSwitchNestedSchema(ctx)
	if len(nested.Attributes) != 14 {
		t.Errorf("global_switch has %d attribute(s), want 14; update globalSwitchKitSpec and this count together",
			len(nested.Attributes))
	}
}

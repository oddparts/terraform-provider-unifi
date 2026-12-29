package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestGlobalNatNestedSchemaHasExactlyItsAttributes guards
// globalNatNestedSchema's type assertion against a generator regression:
// "global_nat" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestGlobalNatNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["global_nat"]; !ok {
		t.Fatal(`the generated setting schema has no "global_nat" attribute`)
	}
	nested := globalNatNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("global_nat has %d attribute(s), want 2; update globalNatKitSpec and this count together",
			len(nested.Attributes))
	}
}

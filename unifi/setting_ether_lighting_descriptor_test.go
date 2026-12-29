package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestEtherLightingNestedSchemaHasExactlyItsAttributes guards
// etherLightingNestedSchema's type assertion against a generator
// regression: "ether_lighting" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual
// problem, so this pins the shape ahead of that.
func TestEtherLightingNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ether_lighting"]; !ok {
		t.Fatal(`the generated setting schema has no "ether_lighting" attribute`)
	}
	nested := etherLightingNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("ether_lighting has %d attribute(s), want 2; update etherLightingKitSpec and this count together",
			len(nested.Attributes))
	}
}

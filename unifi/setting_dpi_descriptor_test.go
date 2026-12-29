package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestDpiNestedSchemaHasExactlyItsAttributes guards dpiNestedSchema's type
// assertion against a generator regression: "dpi" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestDpiNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["dpi"]; !ok {
		t.Fatal(`the generated setting schema has no "dpi" attribute`)
	}
	nested := dpiNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("dpi has %d attribute(s), want 2; update dpiKitSpec and this count together",
			len(nested.Attributes))
	}
}

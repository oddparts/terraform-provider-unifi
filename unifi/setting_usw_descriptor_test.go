package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestUswNestedSchemaHasExactlyItsAttributes guards uswNestedSchema's
// type assertion against a generator regression: "usw" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestUswNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["usw"]; !ok {
		t.Fatal(`the generated setting schema has no "usw" attribute`)
	}
	nested := uswNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("usw has %d attribute(s), want 1; update uswKitSpec and this count together",
			len(nested.Attributes))
	}
}

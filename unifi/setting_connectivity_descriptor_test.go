package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestConnectivityNestedSchemaHasExactlyItsAttributes guards
// connectivityNestedSchema's type assertion against a generator
// regression: "connectivity" moving off SingleNestedAttribute would panic
// every conformance test above instead of naming the actual problem, so
// this pins the shape ahead of that.
func TestConnectivityNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["connectivity"]; !ok {
		t.Fatal(`the generated setting schema has no "connectivity" attribute`)
	}
	nested := connectivityNestedSchema(ctx)
	if len(nested.Attributes) != 5 {
		t.Errorf("connectivity has %d attribute(s), want 5; update connectivityKitSpec and this count together",
			len(nested.Attributes))
	}
}

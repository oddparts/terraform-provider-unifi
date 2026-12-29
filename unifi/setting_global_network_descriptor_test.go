package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestGlobalNetworkNestedSchemaHasExactlyItsAttributes guards
// globalNetworkNestedSchema's type assertion against a generator
// regression: "global_network" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual
// problem, so this pins the shape ahead of that.
func TestGlobalNetworkNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["global_network"]; !ok {
		t.Fatal(`the generated setting schema has no "global_network" attribute`)
	}
	nested := globalNetworkNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("global_network has %d attribute(s), want 1; update globalNetworkKitSpec and this count together",
			len(nested.Attributes))
	}
}

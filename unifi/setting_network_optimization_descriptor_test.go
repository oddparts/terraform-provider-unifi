package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestNetworkOptimizationNestedSchemaHasExactlyItsAttributes guards
// networkOptimizationNestedSchema's type assertion against a generator
// regression: "network_optimization" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual problem,
// so this pins the shape ahead of that.
func TestNetworkOptimizationNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["network_optimization"]; !ok {
		t.Fatal(`the generated setting schema has no "network_optimization" attribute`)
	}
	nested := networkOptimizationNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("network_optimization has %d attribute(s), want 1; update "+
			"networkOptimizationKitSpec and this count together", len(nested.Attributes))
	}
}

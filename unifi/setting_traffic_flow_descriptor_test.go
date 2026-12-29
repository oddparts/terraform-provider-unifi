package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestTrafficFlowNestedSchemaHasExactlyItsAttributes guards
// trafficFlowNestedSchema's type assertion against a generator regression:
// "traffic_flow" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestTrafficFlowNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["traffic_flow"]; !ok {
		t.Fatal(`the generated setting schema has no "traffic_flow" attribute`)
	}
	nested := trafficFlowNestedSchema(ctx)
	if len(nested.Attributes) != 4 {
		t.Errorf("traffic_flow has %d attribute(s), want 4; update trafficFlowKitSpec and this count together",
			len(nested.Attributes))
	}
}

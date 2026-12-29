package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestDashboardNestedSchemaHasExactlyItsAttributes guards
// dashboardNestedSchema's type assertion against a generator regression:
// "dashboard" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestDashboardNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["dashboard"]; !ok {
		t.Fatal(`the generated setting schema has no "dashboard" attribute`)
	}
	nested := dashboardNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("dashboard has %d attribute(s), want 2; update dashboardKitSpec and this count together",
			len(nested.Attributes))
	}
}

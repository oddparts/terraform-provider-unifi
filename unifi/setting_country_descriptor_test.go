package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestCountryNestedSchemaHasExactlyItsAttributes guards countryNestedSchema's
// type assertion against a generator regression: "country" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestCountryNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["country"]; !ok {
		t.Fatal(`the generated setting schema has no "country" attribute`)
	}
	nested := countryNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("country has %d attribute(s), want 1; update countryKitSpec and this count together",
			len(nested.Attributes))
	}
}

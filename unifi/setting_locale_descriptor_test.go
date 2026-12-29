package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestLocaleNestedSchemaHasExactlyItsAttributes guards localeNestedSchema's
// type assertion against a generator regression: "locale" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestLocaleNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["locale"]; !ok {
		t.Fatal(`the generated setting schema has no "locale" attribute`)
	}
	nested := localeNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("locale has %d attribute(s), want 1; update localeKitSpec and this count together",
			len(nested.Attributes))
	}
}

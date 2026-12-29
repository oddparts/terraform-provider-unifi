package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestSslInspectionNestedSchemaHasExactlyItsAttributes guards
// sslInspectionNestedSchema's type assertion against a generator
// regression: "ssl_inspection" moving off SingleNestedAttribute would
// panic every conformance test above instead of naming the actual
// problem, so this pins the shape ahead of that.
func TestSslInspectionNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ssl_inspection"]; !ok {
		t.Fatal(`the generated setting schema has no "ssl_inspection" attribute`)
	}
	nested := sslInspectionNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("ssl_inspection has %d attribute(s), want 1; update sslInspectionKitSpec and this count together",
			len(nested.Attributes))
	}
}

package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestTeleportNestedSchemaHasExactlyItsAttributes guards
// teleportNestedSchema's type assertion against a generator regression:
// "teleport" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that.
func TestTeleportNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["teleport"]; !ok {
		t.Fatal(`the generated setting schema has no "teleport" attribute`)
	}
	nested := teleportNestedSchema(ctx)
	if len(nested.Attributes) != 2 {
		t.Errorf("teleport has %d attribute(s), want 2; update teleportKitSpec and this count together",
			len(nested.Attributes))
	}
}

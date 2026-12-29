package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestIpsecNestedSchemaHasExactlyItsAttributes guards ipsecNestedSchema's
// type assertion against a generator regression: "ipsec" moving off
// SingleNestedAttribute would panic every conformance test above instead of
// naming the actual problem, so this pins the shape ahead of that.
func TestIpsecNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["ipsec"]; !ok {
		t.Fatal(`the generated setting schema has no "ipsec" attribute`)
	}
	nested := ipsecNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("ipsec has %d attribute(s), want 1; update ipsecKitSpec and this count together",
			len(nested.Attributes))
	}
}

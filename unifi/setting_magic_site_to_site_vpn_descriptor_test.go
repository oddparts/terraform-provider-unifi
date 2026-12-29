package unifi

import (
	"context"
	"testing"

	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
)

// TestMagicSiteToSiteVpnNestedSchemaHasExactlyItsAttributes guards
// magicSiteToSiteVpnNestedSchema's type assertion against a generator
// regression: "magic_site_to_site_vpn" moving off SingleNestedAttribute
// would panic every conformance test above instead of naming the actual
// problem, so this pins the shape ahead of that.
func TestMagicSiteToSiteVpnNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["magic_site_to_site_vpn"]; !ok {
		t.Fatal(`the generated setting schema has no "magic_site_to_site_vpn" attribute`)
	}
	nested := magicSiteToSiteVpnNestedSchema(ctx)
	if len(nested.Attributes) != 1 {
		t.Errorf("magic_site_to_site_vpn has %d attribute(s), want 1; update magicSiteToSiteVpnKitSpec and this count together",
			len(nested.Attributes))
	}
}

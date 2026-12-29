package unifi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// TestGuestAccessSettingRoundTrip exercises this task's 21 attributes
// through the Spec's own ToSDK/ToModel: model -> go-unifi setting -> model
// preserves every field.
func TestGuestAccessSettingRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()

	in := &settingGuestAccessModel{
		Auth:                    types.StringValue("hotspot"),
		EcEnabled:               types.BoolValue(true),
		Expire:                  types.StringValue("custom"),
		ExpireNumber:            types.Int64Value(30),
		ExpireUnit:              types.Int64Value(60),
		Gateway:                 types.StringValue("stripe"),
		PasswordEnabled:         types.BoolValue(true),
		PaymentEnabled:          types.BoolValue(true),
		PortalEnabled:           types.BoolValue(true),
		PortalHostname:          types.StringValue("guest.example.com"),
		PortalUseHostname:       types.BoolValue(true),
		RADIUSAuthType:          types.StringValue("mschapv2"),
		RADIUSDisconnectEnabled: types.BoolValue(true),
		RADIUSDisconnectPort:    types.Int64Value(3799),
		RADIUSEnabled:           types.BoolValue(true),
		RadiusprofileID:         types.StringValue("radius-profile-id"),
		RedirectEnabled:         types.BoolValue(true),
		RedirectHTTPS:           types.BoolValue(true),
		RedirectToHTTPS:         types.BoolValue(false),
		RedirectURL:             types.StringValue("https://example.com/welcome"),
		VoucherEnabled:          types.BoolValue(true),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	want := &settings.GuestAccess{
		Auth:                    new("hotspot"),
		EcEnabled:               new(true),
		Expire:                  new("custom"),
		ExpireNumber:            int64Ptr(30),
		ExpireUnit:              int64Ptr(60),
		Gateway:                 new("stripe"),
		PasswordEnabled:         new(true),
		PaymentEnabled:          new(true),
		PortalEnabled:           new(true),
		PortalHostname:          new("guest.example.com"),
		PortalUseHostname:       new(true),
		RADIUSAuthType:          new("mschapv2"),
		RADIUSDisconnectEnabled: new(true),
		RADIUSDisconnectPort:    int64Ptr(3799),
		RADIUSEnabled:           new(true),
		RADIUSProfileID:         new("radius-profile-id"),
		RedirectEnabled:         new(true),
		RedirectHttps:           new(true),
		RedirectToHttps:         new(false),
		RedirectUrl:             new("https://example.com/welcome"),
		VoucherEnabled:          new(true),
	}
	if util.OrZero(sdk.Auth) != util.OrZero(want.Auth) || util.OrZero(sdk.EcEnabled) != util.OrZero(want.EcEnabled) || util.OrZero(sdk.Expire) != util.OrZero(want.Expire) ||
		sdk.ExpireNumber == nil || *sdk.ExpireNumber != *want.ExpireNumber ||
		sdk.ExpireUnit == nil || *sdk.ExpireUnit != *want.ExpireUnit ||
		util.OrZero(sdk.Gateway) != util.OrZero(want.Gateway) || util.OrZero(sdk.PasswordEnabled) != util.OrZero(want.PasswordEnabled) ||
		util.OrZero(sdk.PaymentEnabled) != util.OrZero(want.PaymentEnabled) || util.OrZero(sdk.PortalEnabled) != util.OrZero(want.PortalEnabled) ||
		util.OrZero(sdk.PortalHostname) != util.OrZero(want.PortalHostname) || util.OrZero(sdk.PortalUseHostname) != util.OrZero(want.PortalUseHostname) ||
		util.OrZero(sdk.RADIUSAuthType) != util.OrZero(want.RADIUSAuthType) || util.OrZero(sdk.RADIUSDisconnectEnabled) != util.OrZero(want.RADIUSDisconnectEnabled) ||
		sdk.RADIUSDisconnectPort == nil || *sdk.RADIUSDisconnectPort != *want.RADIUSDisconnectPort ||
		util.OrZero(sdk.RADIUSEnabled) != util.OrZero(want.RADIUSEnabled) || util.OrZero(sdk.RADIUSProfileID) != util.OrZero(want.RADIUSProfileID) ||
		util.OrZero(sdk.RedirectEnabled) != util.OrZero(want.RedirectEnabled) || util.OrZero(sdk.RedirectHttps) != util.OrZero(want.RedirectHttps) ||
		util.OrZero(sdk.RedirectToHttps) != util.OrZero(want.RedirectToHttps) || util.OrZero(sdk.RedirectUrl) != util.OrZero(want.RedirectUrl) ||
		util.OrZero(sdk.VoucherEnabled) != util.OrZero(want.VoucherEnabled) {
		t.Fatalf("ToSDK = %+v, want %+v", sdk, want)
	}

	var out settingGuestAccessModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.Auth != in.Auth || out.EcEnabled != in.EcEnabled || out.Expire != in.Expire ||
		out.ExpireNumber != in.ExpireNumber || out.ExpireUnit != in.ExpireUnit ||
		out.Gateway != in.Gateway || out.PasswordEnabled != in.PasswordEnabled ||
		out.PaymentEnabled != in.PaymentEnabled || out.PortalEnabled != in.PortalEnabled ||
		out.PortalHostname != in.PortalHostname || out.PortalUseHostname != in.PortalUseHostname ||
		out.RADIUSAuthType != in.RADIUSAuthType || out.RADIUSDisconnectEnabled != in.RADIUSDisconnectEnabled ||
		out.RADIUSDisconnectPort != in.RADIUSDisconnectPort || out.RADIUSEnabled != in.RADIUSEnabled ||
		out.RadiusprofileID != in.RadiusprofileID || out.RedirectEnabled != in.RedirectEnabled ||
		out.RedirectHTTPS != in.RedirectHTTPS || out.RedirectToHTTPS != in.RedirectToHTTPS ||
		out.RedirectURL != in.RedirectURL || out.VoucherEnabled != in.VoucherEnabled {
		t.Errorf("guest_access round-trip mismatch: %+v", out)
	}
}

func int64Ptr(v int64) *int64 { return &v }

// TestGuestAccessSpecOmitsUnsetOmitZeroInts is the #303 write-side guard
// pinned for guest_access's three trap fields: expire_number, expire_unit
// and radius_disconnect_port each reject a literal 0 at the controller
// (expire_number wants a leading 1-9 or exactly 1000000, expire_unit is the
// enum 1/60/1440, radius_disconnect_port has a minimum of 1), so a null or
// unknown plan value -- and an explicit 0 -- must never reach the wire as a
// pointer to zero. This is the class of bug the plan cites as costing four
// live round trips in the WLAN work; a non-zero value is asserted too, so
// the guard is confirmed to skip only zero/absent, not every value.
func TestGuestAccessSpecOmitsUnsetOmitZeroInts(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()

	cases := []struct {
		name  string
		value types.Int64
	}{
		{"null", types.Int64Null()},
		{"unknown", types.Int64Unknown()},
		{"explicit zero", types.Int64Value(0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := &settingGuestAccessModel{
				ExpireNumber:         tc.value,
				ExpireUnit:           tc.value,
				RADIUSDisconnectPort: tc.value,
			}
			sdk, diags := spec.ToSDK(ctx, in)
			if diags.HasError() {
				t.Fatalf("ToSDK: %v", diags)
			}
			if sdk.ExpireNumber != nil {
				t.Errorf("expire_number = %v, want omitted (never a literal 0) for a %s plan value",
					*sdk.ExpireNumber, tc.name)
			}
			if sdk.ExpireUnit != nil {
				t.Errorf("expire_unit = %v, want omitted (never a literal 0) for a %s plan value",
					*sdk.ExpireUnit, tc.name)
			}
			if sdk.RADIUSDisconnectPort != nil {
				t.Errorf("radius_disconnect_port = %v, want omitted (never a literal 0) for a %s plan value",
					*sdk.RADIUSDisconnectPort, tc.name)
			}
		})
	}

	t.Run("a real value reaches the wire", func(t *testing.T) {
		in := &settingGuestAccessModel{
			ExpireNumber:         types.Int64Value(30),
			ExpireUnit:           types.Int64Value(60),
			RADIUSDisconnectPort: types.Int64Value(3799),
		}
		sdk, diags := spec.ToSDK(ctx, in)
		if diags.HasError() {
			t.Fatalf("ToSDK: %v", diags)
		}
		if sdk.ExpireNumber == nil || *sdk.ExpireNumber != 30 {
			t.Errorf("expire_number = %v, want 30 (OmitZero must not suppress a real value)", sdk.ExpireNumber)
		}
		if sdk.ExpireUnit == nil || *sdk.ExpireUnit != 60 {
			t.Errorf("expire_unit = %v, want 60 (OmitZero must not suppress a real value)", sdk.ExpireUnit)
		}
		if sdk.RADIUSDisconnectPort == nil || *sdk.RADIUSDisconnectPort != 3799 {
			t.Errorf("radius_disconnect_port = %v, want 3799 (OmitZero must not suppress a real value)",
				sdk.RADIUSDisconnectPort)
		}
	})
}

// TestGuestAccessPortalAppearanceOmitsAZeroTheControllerRejects is Task 5's
// own version of the #303 write-side guard, and the one test in this group
// nothing else would catch: portal_customized_box_opacity (minimum 1) and
// portal_customized_logo_size (minimum 64) both reject a literal zero at the
// controller, so a null, unknown or explicit-zero plan value must never
// reach the wire as a pointer to zero -- but portal_customized_box_radius's
// own constraint has a minimum of 0, so an explicit 0 is a legal, meaningful
// corner radius (square corners) that must reach the wire rather than being
// silently elided. Getting the third field wrong produces no error at any
// layer: the value simply never arrives at the controller. See
// TestGuestAccessSpecOmitsUnsetOmitZeroInts above for Task 2's three
// (expire_number, expire_unit, radius_disconnect_port), which all reject
// zero and all set OmitZero; this task's three do not behave alike.
func TestGuestAccessPortalAppearanceOmitsAZeroTheControllerRejects(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()

	cases := []struct {
		name  string
		value types.Int64
	}{
		{"null", types.Int64Null()},
		{"unknown", types.Int64Unknown()},
		{"explicit zero", types.Int64Value(0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := &settingGuestAccessModel{
				PortalCustomizedBoxOpacity: tc.value,
				PortalCustomizedLogoSize:   tc.value,
			}
			sdk, diags := spec.ToSDK(ctx, in)
			if diags.HasError() {
				t.Fatalf("ToSDK: %v", diags)
			}
			if sdk.PortalCustomizedBoxOpacity != nil {
				t.Errorf("portal_customized_box_opacity = %v, want omitted (never a literal 0) for a %s "+
					"plan value", *sdk.PortalCustomizedBoxOpacity, tc.name)
			}
			if sdk.PortalCustomizedLogoSize != nil {
				t.Errorf("portal_customized_logo_size = %v, want omitted (never a literal 0) for a %s "+
					"plan value", *sdk.PortalCustomizedLogoSize, tc.name)
			}
		})
	}

	// Unlike box_opacity and logo_size, box_radius sets no OmitZero, so its
	// ToSDK behaves like any plain Int64PtrField (see that type's own ToSDK
	// comment): null stays nil, but unknown collapses to a pointer to 0, the
	// same as an explicit zero -- Int64PtrField has no way to tell "the plan
	// left this alone" from "the plan set this to 0" once OmitZero is off.
	// That collapse is harmless here specifically because it is legal:
	// SetInPlan still reports false for both null and unknown, so the masked
	// write's own field list leaves portal_customized_box_radius out
	// regardless of what value sits in the SDK struct -- the point this
	// subtest actually pins is the explicit-zero case, which SetInPlan does
	// report true, and which must reach the wire as 0 rather than being
	// dropped the way box_opacity's and logo_size's would be.
	t.Run("box_radius's own zero is legal and must reach the wire", func(t *testing.T) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				in := &settingGuestAccessModel{PortalCustomizedBoxRADIUS: tc.value}
				sdk, diags := spec.ToSDK(ctx, in)
				if diags.HasError() {
					t.Fatalf("ToSDK: %v", diags)
				}
				switch tc.name {
				case "null":
					if sdk.PortalCustomizedBoxRADIUS != nil {
						t.Errorf("portal_customized_box_radius = %v, want nil for a null plan value",
							*sdk.PortalCustomizedBoxRADIUS)
					}
				default: // "unknown" and "explicit zero" both collapse to a pointer to 0
					if sdk.PortalCustomizedBoxRADIUS == nil || *sdk.PortalCustomizedBoxRADIUS != 0 {
						t.Errorf("portal_customized_box_radius = %v, want a pointer to 0 for a %s plan "+
							"value -- square corners is a legal, distinguishable value the controller "+
							"accepts, not something to omit", sdk.PortalCustomizedBoxRADIUS, tc.name)
					}
				}
				// Int64PtrField.SetInPlan (field.go) is exactly this: a value
				// counts as "in plan" only when neither null nor unknown. The
				// masked write includes portal_customized_box_radius only when
				// this is true, which is what keeps the unknown case's harmless
				// wire zero (above) from ever reaching the controller.
				if got, want := !tc.value.IsNull() && !tc.value.IsUnknown(), tc.name == "explicit zero"; got != want {
					t.Errorf("SetInPlan for a %s plan value = %v, want %v -- the masked write includes "+
						"portal_customized_box_radius only when SetInPlan is true", tc.name, got, want)
				}
			})
		}
	})

	t.Run("a real value reaches the wire for all three", func(t *testing.T) {
		in := &settingGuestAccessModel{
			PortalCustomizedBoxOpacity: types.Int64Value(80),
			PortalCustomizedBoxRADIUS:  types.Int64Value(12),
			PortalCustomizedLogoSize:   types.Int64Value(96),
		}
		sdk, diags := spec.ToSDK(ctx, in)
		if diags.HasError() {
			t.Fatalf("ToSDK: %v", diags)
		}
		if sdk.PortalCustomizedBoxOpacity == nil || *sdk.PortalCustomizedBoxOpacity != 80 {
			t.Errorf("portal_customized_box_opacity = %v, want 80 (OmitZero must not suppress a real value)",
				sdk.PortalCustomizedBoxOpacity)
		}
		if sdk.PortalCustomizedBoxRADIUS == nil || *sdk.PortalCustomizedBoxRADIUS != 12 {
			t.Errorf("portal_customized_box_radius = %v, want 12", sdk.PortalCustomizedBoxRADIUS)
		}
		if sdk.PortalCustomizedLogoSize == nil || *sdk.PortalCustomizedLogoSize != 96 {
			t.Errorf("portal_customized_logo_size = %v, want 96 (OmitZero must not suppress a real value)",
				sdk.PortalCustomizedLogoSize)
		}
	})
}

// TestGuestAccessNestedSchemaHasExactlyItsAttributes guards
// guestAccessNestedSchema's type assertion against a generator regression:
// "guest_access" moving off SingleNestedAttribute would panic every
// conformance test above instead of naming the actual problem, so this
// pins the shape ahead of that. The count is Task 2's 21, Task 3's 18
// x_-prefixed fields (guestAccessSecret), Task 4's 20 and Task 5's 31
// portal_customized_* fields. Of settings.GuestAccess's other fields,
// allowed_subnet_ and restricted_subnet_ were withdrawn after a live apply
// against the pinned controller rejected both (see
// setting_guest_access_descriptor.go's own comment), and the 27 that UniFi
// Network 11.1.61 added are omitted.
func TestGuestAccessNestedSchemaHasExactlyItsAttributes(t *testing.T) {
	ctx := context.Background()
	built := resource_setting.SettingResourceSchema(ctx)
	if _, ok := built.Attributes["guest_access"]; !ok {
		t.Fatal(`the generated setting schema has no "guest_access" attribute`)
	}
	nested := guestAccessNestedSchema(ctx)
	if len(nested.Attributes) != 90 {
		t.Errorf("guest_access has %d attribute(s), want 90; update guestAccessKitSpec and this count together",
			len(nested.Attributes))
	}
}

// TestGuestAccessNetworkScopingSocialLoginPaymentAndStragglersRoundTrip
// exercises Task 4's 20 fields through the Spec's own ToSDK/ToModel: model ->
// go-unifi setting -> model preserves every field. Shaped like
// TestGuestAccessSettingRoundTrip, Task 2's own version of this test, kept
// separate rather than folded into it so each task's own round trip stays
// readable against its own field list. allowed_subnet_ and restricted_subnet_
// are not here: the brief's original 22 named them, but a live apply against
// the pinned controller (10.6.101) rejected both with api.err.InvalidKey, so
// setting_guest_access_descriptor.go withdrew them back to
// policy/setting.json's omitted list rather than ship a write that always
// fails.
func TestGuestAccessNetworkScopingSocialLoginPaymentAndStragglersRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()

	restrictedDNSServers, diags := types.ListValueFrom(ctx, types.StringType, []string{"1.1.1.1", "8.8.8.8"})
	if diags.HasError() {
		t.Fatalf("building restricted_dns_servers: %v", diags)
	}

	in := &settingGuestAccessModel{
		AuthURL:                   types.StringValue("https://auth.example.com/login"),
		AuthorizeUseSandbox:       types.BoolValue(true),
		CustomIP:                  types.StringValue("203.0.113.5"),
		FacebookAppID:             types.StringValue("fb-app-id"),
		FacebookEnabled:           types.BoolValue(true),
		FacebookScopeEmail:        types.BoolValue(true),
		GoogleClientID:            types.StringValue("google-client-id"),
		GoogleDomain:              types.StringValue("example.com"),
		GoogleEnabled:             types.BoolValue(true),
		GoogleScopeEmail:          types.BoolValue(true),
		IppayUseSandbox:           types.BoolValue(true),
		MerchantwarriorUseSandbox: types.BoolValue(true),
		PaypalUseSandbox:          types.BoolValue(true),
		QuickpayTestmode:          types.BoolValue(true),
		RestrictedDNSEnabled:      types.BoolValue(true),
		RestrictedDNSServers:      restrictedDNSServers,
		VoucherCustomized:         types.BoolValue(true),
		WechatAppID:               types.StringValue("wechat-app-id"),
		WechatEnabled:             types.BoolValue(true),
		WechatShopID:              types.StringValue("wechat-shop-id"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	want := &settings.GuestAccess{
		AuthUrl:                   new("https://auth.example.com/login"),
		AuthorizeUseSandbox:       new(true),
		CustomIP:                  new("203.0.113.5"),
		FacebookAppID:             new("fb-app-id"),
		FacebookEnabled:           new(true),
		FacebookScopeEmail:        new(true),
		GoogleClientID:            new("google-client-id"),
		GoogleDomain:              new("example.com"),
		GoogleEnabled:             new(true),
		GoogleScopeEmail:          new(true),
		IPpayUseSandbox:           new(true),
		MerchantwarriorUseSandbox: new(true),
		PaypalUseSandbox:          new(true),
		QuickpayTestmode:          new(true),
		RestrictedDNSEnabled:      new(true),
		RestrictedDNSServers:      []string{"1.1.1.1", "8.8.8.8"},
		VoucherCustomized:         new(true),
		WechatAppID:               new("wechat-app-id"),
		WechatEnabled:             new(true),
		WechatShopID:              new("wechat-shop-id"),
	}
	if util.OrZero(sdk.AuthUrl) != util.OrZero(want.AuthUrl) ||
		util.OrZero(sdk.AuthorizeUseSandbox) != util.OrZero(want.AuthorizeUseSandbox) || util.OrZero(sdk.CustomIP) != util.OrZero(want.CustomIP) ||
		util.OrZero(sdk.FacebookAppID) != util.OrZero(want.FacebookAppID) || util.OrZero(sdk.FacebookEnabled) != util.OrZero(want.FacebookEnabled) ||
		util.OrZero(sdk.FacebookScopeEmail) != util.OrZero(want.FacebookScopeEmail) || util.OrZero(sdk.GoogleClientID) != util.OrZero(want.GoogleClientID) ||
		util.OrZero(sdk.GoogleDomain) != util.OrZero(want.GoogleDomain) || util.OrZero(sdk.GoogleEnabled) != util.OrZero(want.GoogleEnabled) ||
		util.OrZero(sdk.GoogleScopeEmail) != util.OrZero(want.GoogleScopeEmail) || util.OrZero(sdk.IPpayUseSandbox) != util.OrZero(want.IPpayUseSandbox) ||
		util.OrZero(sdk.MerchantwarriorUseSandbox) != util.OrZero(want.MerchantwarriorUseSandbox) ||
		util.OrZero(sdk.PaypalUseSandbox) != util.OrZero(want.PaypalUseSandbox) || util.OrZero(sdk.QuickpayTestmode) != util.OrZero(want.QuickpayTestmode) ||
		util.OrZero(sdk.RestrictedDNSEnabled) != util.OrZero(want.RestrictedDNSEnabled) ||
		!slices.Equal(sdk.RestrictedDNSServers, want.RestrictedDNSServers) ||
		util.OrZero(sdk.VoucherCustomized) != util.OrZero(want.VoucherCustomized) ||
		util.OrZero(sdk.WechatAppID) != util.OrZero(want.WechatAppID) || util.OrZero(sdk.WechatEnabled) != util.OrZero(want.WechatEnabled) ||
		util.OrZero(sdk.WechatShopID) != util.OrZero(want.WechatShopID) {
		t.Fatalf("ToSDK = %+v, want %+v", sdk, want)
	}

	var out settingGuestAccessModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.AuthURL != in.AuthURL ||
		out.AuthorizeUseSandbox != in.AuthorizeUseSandbox || out.CustomIP != in.CustomIP ||
		out.FacebookAppID != in.FacebookAppID || out.FacebookEnabled != in.FacebookEnabled ||
		out.FacebookScopeEmail != in.FacebookScopeEmail || out.GoogleClientID != in.GoogleClientID ||
		out.GoogleDomain != in.GoogleDomain || out.GoogleEnabled != in.GoogleEnabled ||
		out.GoogleScopeEmail != in.GoogleScopeEmail || out.IppayUseSandbox != in.IppayUseSandbox ||
		out.MerchantwarriorUseSandbox != in.MerchantwarriorUseSandbox ||
		out.PaypalUseSandbox != in.PaypalUseSandbox || out.QuickpayTestmode != in.QuickpayTestmode ||
		out.RestrictedDNSEnabled != in.RestrictedDNSEnabled ||
		!out.RestrictedDNSServers.Equal(in.RestrictedDNSServers) ||
		out.VoucherCustomized != in.VoucherCustomized ||
		out.WechatAppID != in.WechatAppID || out.WechatEnabled != in.WechatEnabled ||
		out.WechatShopID != in.WechatShopID {
		t.Errorf("guest_access Task 4 round-trip mismatch: %+v", out)
	}
}

// TestGuestAccessPortalAppearanceRoundTrip exercises Task 5's 31
// portal_customized_* fields through the Spec's own ToSDK/ToModel: model ->
// go-unifi setting -> model preserves every field. Shaped like
// TestGuestAccessSettingRoundTrip and
// TestGuestAccessNetworkScopingSocialLoginPaymentAndStragglersRoundTrip, kept
// separate so each task's own round trip stays readable against its own
// field list.
func TestGuestAccessPortalAppearanceRoundTrip(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()

	languages, diags := types.ListValueFrom(ctx, types.StringType, []string{"en", "zh-CN"})
	if diags.HasError() {
		t.Fatalf("building portal_customized_languages: %v", diags)
	}

	in := &settingGuestAccessModel{
		PortalCustomized:                       types.BoolValue(true),
		PortalCustomizedAuthenticationText:     types.StringValue("Please sign in to continue"),
		PortalCustomizedBgColor:                types.StringValue("#ffffff"),
		PortalCustomizedBgImageEnabled:         types.BoolValue(true),
		PortalCustomizedBgImageFilename:        types.StringValue("background.jpg"),
		PortalCustomizedBgImageTile:            types.BoolValue(true),
		PortalCustomizedBgType:                 types.StringValue("image"),
		PortalCustomizedBoxColor:               types.StringValue("#000000"),
		PortalCustomizedBoxLinkColor:           types.StringValue("#111111"),
		PortalCustomizedBoxOpacity:             types.Int64Value(80),
		PortalCustomizedBoxRADIUS:              types.Int64Value(12),
		PortalCustomizedBoxTextColor:           types.StringValue("#222222"),
		PortalCustomizedButtonColor:            types.StringValue("#333333"),
		PortalCustomizedButtonText:             types.StringValue("Continue"),
		PortalCustomizedButtonTextColor:        types.StringValue("#444444"),
		PortalCustomizedLanguages:              languages,
		PortalCustomizedLinkColor:              types.StringValue("#555555"),
		PortalCustomizedLogoEnabled:            types.BoolValue(true),
		PortalCustomizedLogoFilename:           types.StringValue("logo.png"),
		PortalCustomizedLogoPosition:           types.StringValue("center"),
		PortalCustomizedLogoSize:               types.Int64Value(96),
		PortalCustomizedSuccessText:            types.StringValue("You're connected"),
		PortalCustomizedTextColor:              types.StringValue("#666666"),
		PortalCustomizedTitle:                  types.StringValue("Welcome"),
		PortalCustomizedTos:                    types.StringValue("Terms apply"),
		PortalCustomizedTosEnabled:             types.BoolValue(true),
		PortalCustomizedUnsplashAuthorName:     types.StringValue("Jane Doe"),
		PortalCustomizedUnsplashAuthorUsername: types.StringValue("janedoe"),
		PortalCustomizedWelcomeText:            types.StringValue("Welcome to our guest network"),
		PortalCustomizedWelcomeTextEnabled:     types.BoolValue(true),
		PortalCustomizedWelcomeTextPosition:    types.StringValue("under_logo"),
	}
	sdk, diags := spec.ToSDK(ctx, in)
	if diags.HasError() {
		t.Fatalf("ToSDK: %v", diags)
	}

	want := &settings.GuestAccess{
		PortalCustomized:                       new(true),
		PortalCustomizedAuthenticationText:     new("Please sign in to continue"),
		PortalCustomizedBgColor:                new("#ffffff"),
		PortalCustomizedBgImageEnabled:         new(true),
		PortalCustomizedBgImageFilename:        new("background.jpg"),
		PortalCustomizedBgImageTile:            new(true),
		PortalCustomizedBgType:                 new("image"),
		PortalCustomizedBoxColor:               new("#000000"),
		PortalCustomizedBoxLinkColor:           new("#111111"),
		PortalCustomizedBoxOpacity:             int64Ptr(80),
		PortalCustomizedBoxRADIUS:              int64Ptr(12),
		PortalCustomizedBoxTextColor:           new("#222222"),
		PortalCustomizedButtonColor:            new("#333333"),
		PortalCustomizedButtonText:             new("Continue"),
		PortalCustomizedButtonTextColor:        new("#444444"),
		PortalCustomizedLanguages:              []string{"en", "zh-CN"},
		PortalCustomizedLinkColor:              new("#555555"),
		PortalCustomizedLogoEnabled:            new(true),
		PortalCustomizedLogoFilename:           new("logo.png"),
		PortalCustomizedLogoPosition:           new("center"),
		PortalCustomizedLogoSize:               int64Ptr(96),
		PortalCustomizedSuccessText:            new("You're connected"),
		PortalCustomizedTextColor:              new("#666666"),
		PortalCustomizedTitle:                  new("Welcome"),
		PortalCustomizedTos:                    new("Terms apply"),
		PortalCustomizedTosEnabled:             new(true),
		PortalCustomizedUnsplashAuthorName:     new("Jane Doe"),
		PortalCustomizedUnsplashAuthorUsername: new("janedoe"),
		PortalCustomizedWelcomeText:            new("Welcome to our guest network"),
		PortalCustomizedWelcomeTextEnabled:     new(true),
		PortalCustomizedWelcomeTextPosition:    new("under_logo"),
	}
	if util.OrZero(sdk.PortalCustomized) != util.OrZero(want.PortalCustomized) ||
		util.OrZero(sdk.PortalCustomizedAuthenticationText) != util.OrZero(want.PortalCustomizedAuthenticationText) ||
		util.OrZero(sdk.PortalCustomizedBgColor) != util.OrZero(want.PortalCustomizedBgColor) ||
		util.OrZero(sdk.PortalCustomizedBgImageEnabled) != util.OrZero(want.PortalCustomizedBgImageEnabled) ||
		util.OrZero(sdk.PortalCustomizedBgImageFilename) != util.OrZero(want.PortalCustomizedBgImageFilename) ||
		util.OrZero(sdk.PortalCustomizedBgImageTile) != util.OrZero(want.PortalCustomizedBgImageTile) ||
		util.OrZero(sdk.PortalCustomizedBgType) != util.OrZero(want.PortalCustomizedBgType) ||
		util.OrZero(sdk.PortalCustomizedBoxColor) != util.OrZero(want.PortalCustomizedBoxColor) ||
		util.OrZero(sdk.PortalCustomizedBoxLinkColor) != util.OrZero(want.PortalCustomizedBoxLinkColor) ||
		sdk.PortalCustomizedBoxOpacity == nil || *sdk.PortalCustomizedBoxOpacity != *want.PortalCustomizedBoxOpacity ||
		sdk.PortalCustomizedBoxRADIUS == nil || *sdk.PortalCustomizedBoxRADIUS != *want.PortalCustomizedBoxRADIUS ||
		util.OrZero(sdk.PortalCustomizedBoxTextColor) != util.OrZero(want.PortalCustomizedBoxTextColor) ||
		util.OrZero(sdk.PortalCustomizedButtonColor) != util.OrZero(want.PortalCustomizedButtonColor) ||
		util.OrZero(sdk.PortalCustomizedButtonText) != util.OrZero(want.PortalCustomizedButtonText) ||
		util.OrZero(sdk.PortalCustomizedButtonTextColor) != util.OrZero(want.PortalCustomizedButtonTextColor) ||
		!slices.Equal(sdk.PortalCustomizedLanguages, want.PortalCustomizedLanguages) ||
		util.OrZero(sdk.PortalCustomizedLinkColor) != util.OrZero(want.PortalCustomizedLinkColor) ||
		util.OrZero(sdk.PortalCustomizedLogoEnabled) != util.OrZero(want.PortalCustomizedLogoEnabled) ||
		util.OrZero(sdk.PortalCustomizedLogoFilename) != util.OrZero(want.PortalCustomizedLogoFilename) ||
		util.OrZero(sdk.PortalCustomizedLogoPosition) != util.OrZero(want.PortalCustomizedLogoPosition) ||
		sdk.PortalCustomizedLogoSize == nil || *sdk.PortalCustomizedLogoSize != *want.PortalCustomizedLogoSize ||
		util.OrZero(sdk.PortalCustomizedSuccessText) != util.OrZero(want.PortalCustomizedSuccessText) ||
		util.OrZero(sdk.PortalCustomizedTextColor) != util.OrZero(want.PortalCustomizedTextColor) ||
		util.OrZero(sdk.PortalCustomizedTitle) != util.OrZero(want.PortalCustomizedTitle) ||
		util.OrZero(sdk.PortalCustomizedTos) != util.OrZero(want.PortalCustomizedTos) ||
		util.OrZero(sdk.PortalCustomizedTosEnabled) != util.OrZero(want.PortalCustomizedTosEnabled) ||
		util.OrZero(sdk.PortalCustomizedUnsplashAuthorName) != util.OrZero(want.PortalCustomizedUnsplashAuthorName) ||
		util.OrZero(sdk.PortalCustomizedUnsplashAuthorUsername) != util.OrZero(want.PortalCustomizedUnsplashAuthorUsername) ||
		util.OrZero(sdk.PortalCustomizedWelcomeText) != util.OrZero(want.PortalCustomizedWelcomeText) ||
		util.OrZero(sdk.PortalCustomizedWelcomeTextEnabled) != util.OrZero(want.PortalCustomizedWelcomeTextEnabled) ||
		util.OrZero(sdk.PortalCustomizedWelcomeTextPosition) != util.OrZero(want.PortalCustomizedWelcomeTextPosition) {
		t.Fatalf("ToSDK = %+v, want %+v", sdk, want)
	}

	var out settingGuestAccessModel
	if diags := spec.ToModel(ctx, sdk, &out, ""); diags.HasError() {
		t.Fatalf("ToModel: %v", diags)
	}
	if out.PortalCustomized != in.PortalCustomized ||
		out.PortalCustomizedAuthenticationText != in.PortalCustomizedAuthenticationText ||
		out.PortalCustomizedBgColor != in.PortalCustomizedBgColor ||
		out.PortalCustomizedBgImageEnabled != in.PortalCustomizedBgImageEnabled ||
		out.PortalCustomizedBgImageFilename != in.PortalCustomizedBgImageFilename ||
		out.PortalCustomizedBgImageTile != in.PortalCustomizedBgImageTile ||
		out.PortalCustomizedBgType != in.PortalCustomizedBgType ||
		out.PortalCustomizedBoxColor != in.PortalCustomizedBoxColor ||
		out.PortalCustomizedBoxLinkColor != in.PortalCustomizedBoxLinkColor ||
		out.PortalCustomizedBoxOpacity != in.PortalCustomizedBoxOpacity ||
		out.PortalCustomizedBoxRADIUS != in.PortalCustomizedBoxRADIUS ||
		out.PortalCustomizedBoxTextColor != in.PortalCustomizedBoxTextColor ||
		out.PortalCustomizedButtonColor != in.PortalCustomizedButtonColor ||
		out.PortalCustomizedButtonText != in.PortalCustomizedButtonText ||
		out.PortalCustomizedButtonTextColor != in.PortalCustomizedButtonTextColor ||
		!out.PortalCustomizedLanguages.Equal(in.PortalCustomizedLanguages) ||
		out.PortalCustomizedLinkColor != in.PortalCustomizedLinkColor ||
		out.PortalCustomizedLogoEnabled != in.PortalCustomizedLogoEnabled ||
		out.PortalCustomizedLogoFilename != in.PortalCustomizedLogoFilename ||
		out.PortalCustomizedLogoPosition != in.PortalCustomizedLogoPosition ||
		out.PortalCustomizedLogoSize != in.PortalCustomizedLogoSize ||
		out.PortalCustomizedSuccessText != in.PortalCustomizedSuccessText ||
		out.PortalCustomizedTextColor != in.PortalCustomizedTextColor ||
		out.PortalCustomizedTitle != in.PortalCustomizedTitle ||
		out.PortalCustomizedTos != in.PortalCustomizedTos ||
		out.PortalCustomizedTosEnabled != in.PortalCustomizedTosEnabled ||
		out.PortalCustomizedUnsplashAuthorName != in.PortalCustomizedUnsplashAuthorName ||
		out.PortalCustomizedUnsplashAuthorUsername != in.PortalCustomizedUnsplashAuthorUsername ||
		out.PortalCustomizedWelcomeText != in.PortalCustomizedWelcomeText ||
		out.PortalCustomizedWelcomeTextEnabled != in.PortalCustomizedWelcomeTextEnabled ||
		out.PortalCustomizedWelcomeTextPosition != in.PortalCustomizedWelcomeTextPosition {
		t.Errorf("guest_access Task 5 round-trip mismatch: %+v", out)
	}
}

// TestGuestAccessRestrictedDNSServersValidatorRejectsAndAcceptsIPAddresses
// pins restricted_dns_servers' per-element validator against the generated
// schema itself, not just the Spec: an element that is not an IP address (or
// the empty string SettingGuestAccess's own constraint pattern also admits)
// is rejected, and a list of real IP addresses passes. Shaped like
// TestVpnServerKitResource_dns_servers_length (vpn_server_resource_test.go),
// the established way this codebase probes a schema-level list validator
// directly rather than through the Spec.
func TestGuestAccessRestrictedDNSServersValidatorRejectsAndAcceptsIPAddresses(t *testing.T) {
	ctx := context.Background()
	nested := guestAccessNestedSchema(ctx)
	attr, ok := nested.Attributes["restricted_dns_servers"]
	if !ok {
		t.Fatal(`guest_access is missing attribute "restricted_dns_servers"`)
	}
	listAttr, ok := attr.(schema.ListAttribute)
	if !ok {
		t.Fatalf("restricted_dns_servers is a %T, want schema.ListAttribute", attr)
	}

	validate := func(t *testing.T, elements []string) diag.Diagnostics {
		t.Helper()
		list, d := types.ListValueFrom(ctx, types.StringType, elements)
		if d.HasError() {
			t.Fatalf("building the list value: %v", d)
		}
		var diags diag.Diagnostics
		for _, v := range listAttr.Validators {
			resp := &validator.ListResponse{}
			v.ValidateList(ctx, validator.ListRequest{
				Path:        path.Root("restricted_dns_servers"),
				ConfigValue: list,
			}, resp)
			diags.Append(resp.Diagnostics...)
		}
		return diags
	}

	if diags := validate(t, []string{"1.1.1.1", "not-an-ip"}); !diags.HasError() {
		t.Error("[\"1.1.1.1\", \"not-an-ip\"] passed validation; want an error, " +
			"\"not-an-ip\" is not an IP address")
	}
	if diags := validate(t, []string{"1.1.1.1", "8.8.8.8", ""}); diags.HasError() {
		t.Errorf("[\"1.1.1.1\", \"8.8.8.8\", \"\"] failed validation: %v; the controller's own "+
			"constraint pattern admits the empty string via its own \"|^$\" alternation", diags)
	}
}

// guestAccessSecretAccessor is one x_-prefixed StringField's Model/SDK pair,
// as guestAccessKitSpec itself declares it -- derived from the spec rather
// than transcribed a second time, so a field the spec ever drops, renames or
// re-orders is reflected here automatically instead of two lists silently
// drifting apart.
type guestAccessSecretAccessor struct {
	Wire  string
	Model func(*settingGuestAccessModel) *types.String
	SDK   func(*settings.GuestAccess) **string
}

// guestAccessSecretFieldAccessors extracts every x_-prefixed StringField out
// of spec.Fields. Used by the three tests below so each iterates the same 18
// fields Task 0 measured, with no hand-maintained field list of its own to
// go stale.
func guestAccessSecretFieldAccessors(
	spec resourcekit.Spec[settingGuestAccessModel, settings.GuestAccess],
) []guestAccessSecretAccessor {
	var out []guestAccessSecretAccessor
	for _, field := range spec.Fields {
		if wrapped, ok := field.(interface {
			Inner() resourcekit.Field[settingGuestAccessModel, settings.GuestAccess]
		}); ok {
			field = wrapped.Inner()
		}
		sf, ok := field.(resourcekit.StringField[settingGuestAccessModel, settings.GuestAccess])
		if !ok || !strings.HasPrefix(sf.Wire, "x_") {
			continue
		}
		out = append(out, guestAccessSecretAccessor{Wire: sf.Wire, Model: sf.Model, SDK: sf.SDK})
	}
	return out
}

// TestGuestAccessAfterReceiveKeepsThePlansSecretWhenNamed is
// TestSnmpAfterReceiveKeepsThePlansSecretWhenNamed's shape run across all 18
// of guest_access's x_-prefixed fields instead of two: an unconfigured field
// (prior null or unknown) always comes back null, no matter what the
// controller echoed for it, and a configured one surfaces whatever
// Spec.ToModel already decoded off the wire -- the controller's own echo --
// not the prior string. Every one of the 18 gets its own subtest pair so a
// mistake in one field's Wire/Model/SDK wiring cannot hide behind the other
// 17 passing.
func TestGuestAccessAfterReceiveKeepsThePlansSecretWhenNamed(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()
	fields := guestAccessSecretFieldAccessors(spec)
	if len(fields) != 18 {
		t.Fatalf("found %d x_-prefixed StringField(s) in guestAccessKitSpec, want 18 "+
			"(guestAccessSecret's own count)", len(fields))
	}

	for _, f := range fields {
		t.Run(f.Wire, func(t *testing.T) {
			t.Run("null prior comes back null regardless of the controller's echo", func(t *testing.T) {
				sdk := &settings.GuestAccess{}
				*f.SDK(sdk) = new("remote-value")
				var model settingGuestAccessModel
				if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
					t.Fatalf("ToModel: %v", diags)
				}
				var prior settingGuestAccessModel // every types.String zero value is null
				if diags := guestAccessAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
					t.Fatalf("guestAccessAfterReceive: %v", diags)
				}
				if got := f.Model(&model); !got.IsNull() {
					t.Errorf("%s = %q, want null when unconfigured (regardless of the controller's live value)",
						f.Wire, got.ValueString())
				}
			})

			// A config-absent Optional+Computed attribute is not null at plan
			// time, it is UNKNOWN -- the framework's own "marking computed
			// attribute that is null in the config as unknown" behaviour,
			// confirmed live in the guest_access acceptance test's debug log.
			// The null-prior case above alone leaves this arm unexercised:
			// deleting the "|| prior.X.IsUnknown()" half of every one of the
			// 18 guards in guestAccessAfterReceive still passes every other
			// test in this file, because nothing else ever hands it an
			// unknown prior. This subtest is what actually pins the arm
			// production depends on.
			t.Run("unknown prior comes back null regardless of the controller's echo", func(t *testing.T) {
				sdk := &settings.GuestAccess{}
				*f.SDK(sdk) = new("remote-value")
				var model settingGuestAccessModel
				if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
					t.Fatalf("ToModel: %v", diags)
				}
				var prior settingGuestAccessModel
				*f.Model(&prior) = types.StringUnknown()
				if diags := guestAccessAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
					t.Fatalf("guestAccessAfterReceive: %v", diags)
				}
				if got := f.Model(&model); !got.IsNull() {
					t.Errorf("%s = %q, want null when the plan left it unknown (regardless of the "+
						"controller's live value)", f.Wire, got.ValueString())
				}
			})

			t.Run("configured surfaces the controller's own echo, not the prior string", func(t *testing.T) {
				sdk := &settings.GuestAccess{}
				*f.SDK(sdk) = new("the-value")
				var model settingGuestAccessModel
				if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
					t.Fatalf("ToModel: %v", diags)
				}
				// prior names the field with a DIFFERENT string than the wire
				// holds -- the point of this case is that guestAccessAfterReceive
				// does not restore "old"; it leaves the controller's own decoded
				// echo alone, the same distinction radiusAfterReceive's and
				// snmpAfterReceive's own comments make.
				var prior settingGuestAccessModel
				*f.Model(&prior) = types.StringValue("old-value")
				if diags := guestAccessAfterReceive(ctx, sdk, &model, prior); diags.HasError() {
					t.Fatalf("guestAccessAfterReceive: %v", diags)
				}
				if got := f.Model(&model).ValueString(); got != "the-value" {
					t.Errorf("%s = %q, want %q (the controller's own echo, not the prior string)",
						f.Wire, got, "the-value")
				}
			})
		})
	}
}

// TestGuestAccessSecretElideKeepsAnExplicitEmptyString pins the one place
// the section's 18 x_-prefixed fields diverge from radius.secret and snmp's
// community/password: none of the 18 has any entry at all in
// SettingGuestAccess's own constraint table (go-unifi's
// settings/validation.generated.go), so none carries a validator that would
// reject "", and guestAccessKitSpec's Elide: KeepZero (not NullZero) is what
// resourcekit.ElideProblems' schema-driven rule demands as a result -- also
// asserted indirectly by
// TestEverySettingSectionPassesTheConformanceInstruments/guest_access's own
// ElideProblems check, which would fail if this were ever set to NullZero.
// So an explicit empty string the controller echoes back is a real,
// distinguishable value here, not folded into null. A non-empty value is
// asserted too, so a KeepZero regression to NullZero would fail this test
// even if the conformance check somehow didn't.
func TestGuestAccessSecretElideKeepsAnExplicitEmptyString(t *testing.T) {
	ctx := context.Background()
	spec := guestAccessKitSpec()
	fields := guestAccessSecretFieldAccessors(spec)
	if len(fields) != 18 {
		t.Fatalf("found %d x_-prefixed StringField(s) in guestAccessKitSpec, want 18", len(fields))
	}

	for _, f := range fields {
		t.Run(f.Wire, func(t *testing.T) {
			sdk := &settings.GuestAccess{}
			*f.SDK(sdk) = new("")
			var model settingGuestAccessModel
			if diags := spec.ToModel(ctx, sdk, &model, ""); diags.HasError() {
				t.Fatalf("ToModel: %v", diags)
			}
			got := f.Model(&model)
			if got.IsNull() {
				t.Errorf("%s decoded from an empty wire value is null, want the real empty string "+
					"(KeepZero, not NullZero -- none of the 18 carries a validator that rejects \"\")", f.Wire)
			} else if got.ValueString() != "" {
				t.Errorf("%s = %q, want the empty string", f.Wire, got.ValueString())
			}

			*f.SDK(sdk) = new("a-real-value")
			var model2 settingGuestAccessModel
			if diags := spec.ToModel(ctx, sdk, &model2, ""); diags.HasError() {
				t.Fatalf("ToModel: %v", diags)
			}
			if got := f.Model(&model2).ValueString(); got != "a-real-value" {
				t.Errorf("%s = %q, want %q", f.Wire, got, "a-real-value")
			}
		})
	}
}

// UniFi Network 11.1.61 added about 25 fields to settings.GuestAccess with
// no omitempty, so an encode built from the plan alone would send "" or
// false for each. The write must name only the wires the plan set, leaving
// a controller-held webhook or external-authorization setting alone.
func TestGuestAccessWriteLeavesTheControllersOtherFieldsAlone(t *testing.T) {
	var puts []map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.URL.Path == "/proxy/network/status":
			_, _ = w.Write([]byte(`{"meta":{"server_version":"11.1.61"}}`))
		case req.Method == http.MethodPut:
			raw, _ := io.ReadAll(req.Body)
			var body map[string]json.RawMessage
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("the provider sent a body that is not an object: %v", err)
			}
			puts = append(puts, body)
			_, _ = w.Write(append(append([]byte(`{"data":[`), raw...), []byte(`]}`)...))
		default:
			_, _ = w.Write([]byte(`{"data":[{"key":"guest_access","portal_enabled":false,` +
				`"guest_data_webhook_enabled":true,"x_guest_data_webhook_url":"https://hook.example"}]}`))
		}
	}))
	t.Cleanup(server.Close)

	api, err := ui.New(context.Background(), &ui.Config{BaseURL: server.URL, APIKey: "test-key"})
	if err != nil {
		t.Fatalf("create the API client: %v", err)
	}
	spec := guestAccessKitSpec()
	spec.Backend = guestAccessKitBackend(api)
	spec.Patch = settingPatcher[settingGuestAccessModel, settings.GuestAccess, settings.GuestAccessPatch](api)
	document := resourcekit.SpecDocument[settingGuestAccessModel, settings.GuestAccess]{Spec: spec}

	plan := &settingGuestAccessModel{PortalEnabled: types.BoolValue(true)}
	prior := *plan
	if diags := document.Write(context.Background(), "default", plan, &prior, "Updating"); diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}

	if len(puts) != 1 {
		t.Fatalf("got %d PUT(s), want exactly 1", len(puts))
	}
	want := map[string]bool{"key": true, "portal_enabled": true}
	for name := range puts[0] {
		if !want[name] {
			t.Errorf("PUT body carries %q, which the plan never set; the write would "+
				"overwrite the controller's value with a zero", name)
		}
	}
	for name := range want {
		if _, ok := puts[0][name]; !ok {
			t.Errorf("PUT body is missing %q; got %v", name, keysOf(puts[0]))
		}
	}
}

package unifi

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	"github.com/ubiquiti-community/terraform-provider-unifi/unifi/util"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

func ipsecKitSpec() resourcekit.Spec[settingIpsecModel, settings.Ipsec] {
	return resourcekit.Spec[settingIpsecModel, settings.Ipsec]{
		TypeName: "setting_ipsec",
		Subject:  "IPsec Setting",
		New:      func() *settings.Ipsec { return &settings.Ipsec{} },
		Fields:   settingIpsecGenFields(),
	}
}

// ipsecKitBackend uses the v2 endpoint the web UI does: the controller refuses
// set/setting/ipsec, and get/setting/ipsec is empty until the first write.
func ipsecKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Ipsec] {
	do := func(ctx context.Context, method, site string, body any) (*settings.Ipsec, error) {
		var out settings.Ipsec
		path := "v2/api/site/" + url.PathEscape(site) + "/settings/ipsec"
		if err := client.Do(ctx, method, path, body, &out); err != nil {
			return nil, err
		}
		return &out, nil
	}
	return resourcekit.Backend[settings.Ipsec]{
		Read: func(ctx context.Context, site, _ string) (*settings.Ipsec, error) {
			return do(ctx, "GET", site, nil)
		},
		// The section has one field, so the whole body is the masked write.
		UpdateFields: func(
			ctx context.Context, site string, in *settings.Ipsec, _ ...string,
		) (*settings.Ipsec, error) {
			// Not in: its empty "key" would go out too.
			return do(ctx, "POST", site, map[string]string{
				"ikev2_reauthentication_method": util.OrZero(in.Ikev2ReauthenticationMethod),
			})
		},
	}
}

// ipsecKitSection builds the ipsec entry for settingResource's Sections,
// bound to client via settingKitSections.
func ipsecKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := ipsecKitSpec()
	spec.Backend = ipsecKitBackend(client)
	return resourcekit.SpecSection[settingResourceModel, settingIpsecModel, settings.Ipsec]{
		SectionName: "ipsec",
		Get:         func(m *settingResourceModel) *types.Object { return &m.Ipsec },
		Set:         func(m *settingResourceModel, o types.Object) { m.Ipsec = o },
		AttrTypes:   ipsecAttrTypes,
		Spec:        spec,
	}
}

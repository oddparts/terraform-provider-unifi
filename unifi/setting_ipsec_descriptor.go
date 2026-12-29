package unifi

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

func ipsecKitSpec() resourcekit.Spec[settingIpsecModel, settings.Ipsec] {
	return resourcekit.Spec[settingIpsecModel, settings.Ipsec]{
		TypeName: "setting_ipsec",
		Subject:  "IPsec Setting",
		New:      func() *settings.Ipsec { return &settings.Ipsec{} },
		Fields:   settingIpsecGenFields(),
		Patch:    ipsecPatchBackend(nil),
	}
}

// ipsecRequest uses the v2 endpoint the web UI does: the controller refuses
// set/setting/ipsec, and get/setting/ipsec is empty until the first write.
func ipsecRequest(ctx context.Context, client *ui.ApiClient, method, site string, body any) (*settings.Ipsec, error) {
	var out settings.Ipsec
	path := "v2/api/site/" + url.PathEscape(site) + "/settings/ipsec"
	if err := client.Do(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func ipsecKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Ipsec] {
	return resourcekit.Backend[settings.Ipsec]{
		Read: func(ctx context.Context, site, _ string) (*settings.Ipsec, error) {
			return ipsecRequest(ctx, client, "GET", site, nil)
		},
	}
}

func ipsecPatchBackend(client *ui.ApiClient) resourcekit.Patcher[settingIpsecModel, settings.Ipsec] {
	return resourcekit.PatchBackend[settingIpsecModel, settings.Ipsec, settings.IpsecPatch]{
		Patch: func(ctx context.Context, site, _ string, p *settings.IpsecPatch) (*settings.Ipsec, error) {
			return ipsecRequest(ctx, client, "POST", site, p)
		},
	}
}

// ipsecKitSection builds the ipsec entry for settingResource's Sections,
// bound to client via settingKitSections.
func ipsecKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := ipsecKitSpec()
	spec.Backend = ipsecKitBackend(client)
	spec.Patch = ipsecPatchBackend(client)
	return resourcekit.SpecSection[settingResourceModel, settingIpsecModel, settings.Ipsec]{
		SectionName: "ipsec",
		Get:         func(m *settingResourceModel) *types.Object { return &m.Ipsec },
		Set:         func(m *settingResourceModel, o types.Object) { m.Ipsec = o },
		AttrTypes:   ipsecAttrTypes,
		Spec:        spec,
	}
}

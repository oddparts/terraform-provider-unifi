package unifi

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// localeNoEdit is the code a controller running inside UniFi OS answers a
// locale write with, on 10.6 and 11 alike: the console owns the timezone. A
// standalone controller stores the write.
const localeNoEdit = "api.err.NoEdit"

func localeKitSpec() resourcekit.Spec[settingLocaleModel, settings.Locale] {
	return resourcekit.Spec[settingLocaleModel, settings.Locale]{
		TypeName: "setting_locale",
		Subject:  "Locale Setting",
		New:      func() *settings.Locale { return &settings.Locale{} },
		Fields:   settingLocaleGenFields(),
	}
}

// localeKitBackend binds localeKitSpec to a client: Read is
// GetSetting[*settings.Locale], UpdateFields is the masked
// UpdateSettingFields -- naming only the fields the plan set.
func localeKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Locale] {
	return resourcekit.Backend[settings.Locale]{
		Read: func(ctx context.Context, site, _ string) (*settings.Locale, error) {
			_, doc, err := ui.GetSetting[*settings.Locale](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return doc, nil
		},
		UpdateFields: func(
			ctx context.Context, site string, in *settings.Locale, fields ...string,
		) (*settings.Locale, error) {
			if err := client.UpdateSettingFields(ctx, site, in, fields...); err != nil {
				return nil, localeWriteError(err)
			}
			return in, nil
		},
	}
}

// localeWriteError says where the locale lives when a UniFi OS console
// refuses the write. The bare code names neither the cause nor the fix. The
// controller's error stays wrapped at the end.
func localeWriteError(err error) error {
	var apiErr *ui.APIError
	if !errors.As(err, &apiErr) ||
		(!strings.Contains(apiErr.Message, localeNoEdit) && apiErr.RC != localeNoEdit) {
		return err
	}
	return fmt.Errorf("this console manages locale; set it in UniFi OS settings: %w", err)
}

// localeKitSection builds the locale entry for settingResource's Sections,
// bound to client via settingKitSections.
func localeKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := localeKitSpec()
	spec.Backend = localeKitBackend(client)
	return resourcekit.SpecSection[settingResourceModel, settingLocaleModel, settings.Locale]{
		SectionName: "locale",
		Get:         func(m *settingResourceModel) *types.Object { return &m.Locale },
		Set:         func(m *settingResourceModel, o types.Object) { m.Locale = o },
		AttrTypes:   localeAttrTypes,
		Spec:        spec,
	}
}

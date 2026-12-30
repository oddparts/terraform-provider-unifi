package unifi

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	ui "oddparts.dev/go-unifi/unifi"
	resource_wlan "oddparts.dev/terraform-provider-unifi/internal/generated/resource_wlan"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
	"oddparts.dev/terraform-provider-unifi/unifi/util"
)

// wlanPrefetched is what Prefetch fetches: AP groups, from which the surface
// defaults ap_group_ids on create when the mode is "all".
type wlanPrefetched struct {
	apGroups []ui.APGroup
}

// AttributeTypes for the two element models that lacked one. ppsk already
// declares its own in wlan_resource.go.
func (m wlanMacFilterModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled": types.BoolType,
		"list":    types.SetType{ElemType: types.StringType},
		"policy":  types.StringType,
	}
}

func (m wlanScheduleModel) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"day_of_week":  types.StringType,
		"start_hour":   types.Int64Type,
		"start_minute": types.Int64Type,
		"duration":     timetypes.GoDurationType{},
		"name":         types.StringType,
	}
}

type wlanCustomField = resourcekit.CustomField[wlanKitModel, ui.WLAN, ui.WLANPatch]

// wlanMacFilterField writes the mac_filter block onto its three flat wires.
func wlanMacFilterField() wlanCustomField {
	return wlanCustomField{
		Wires: []string{"mac_filter_enabled", "mac_filter_list", "mac_filter_policy"},
		Write: func(ctx context.Context, c resourcekit.Change[wlanKitModel], p *ui.WLANPatch) diag.Diagnostics {
			if c.Plan.MACFilter.IsNull() || c.Plan.MACFilter.IsUnknown() {
				return nil
			}
			var block wlanMacFilterModel
			diags := c.Next.MACFilter.As(ctx, &block, basetypes.ObjectAsOptions{})
			if diags.HasError() {
				return diags
			}
			p.MACFilterEnabled = ui.Set(block.Enabled.ValueBool())
			// A WLAN created without the block stores "" for its policy, which
			// the controller refuses on a write.
			if policy := block.Policy; !policy.IsNull() && !policy.IsUnknown() {
				p.MACFilterPolicy = ui.Set(policy.ValueString())
			}
			var macs []string
			if !block.List.IsNull() && !block.List.IsUnknown() {
				diags.Append(block.List.ElementsAs(ctx, &macs, false)...)
			}
			p.MACFilterList = ui.SetSlice(macs)
			return diags
		},
		Read: func(ctx context.Context, sdk *ui.WLAN, _ resourcekit.Received[wlanKitModel], model *wlanKitModel) diag.Diagnostics {
			object, diags := decodeWlanMacFilter(sdk)
			model.MACFilter = object
			return diags
		},
	}
}

func decodeWlanMacFilter(sdk *ui.WLAN) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	list := types.SetNull(types.StringType)
	if len(sdk.MACFilterList) > 0 {
		values := make([]attr.Value, len(sdk.MACFilterList))
		for i, mac := range sdk.MACFilterList {
			values[i] = types.StringValue(mac)
		}
		set, d := types.SetValue(types.StringType, values)
		diags.Append(d...)
		list = set
	}
	policy := types.StringNull()
	if util.OrZero(sdk.MACFilterPolicy) != "" {
		policy = types.StringValue(util.OrZero(sdk.MACFilterPolicy))
	}
	object, d := types.ObjectValue(wlanMacFilterModel{}.AttributeTypes(), map[string]attr.Value{
		"enabled": types.BoolValue(util.OrZero(sdk.MACFilterEnabled)),
		"list":    list,
		"policy":  policy,
	})
	diags.Append(d...)
	return object, diags
}

// wlanScheduleField writes one single-day element per schedule block. A read
// expands an element into a block per day, since the controller can hold
// multi-day elements the provider never writes.
func wlanScheduleField() wlanCustomField {
	return wlanCustomField{
		Wires: []string{"schedule_with_duration", "schedule_enabled"},
		Write: func(ctx context.Context, c resourcekit.Change[wlanKitModel], p *ui.WLANPatch) diag.Diagnostics {
			var diags diag.Diagnostics
			var entries []wlanScheduleModel
			if !c.Next.Schedule.IsNull() && !c.Next.Schedule.IsUnknown() {
				diags.Append(c.Next.Schedule.ElementsAs(ctx, &entries, false)...)
			}
			var schedule []ui.WLANScheduleWithDuration
			for _, entry := range entries {
				schedule = append(schedule, ui.WLANScheduleWithDuration{
					StartDaysOfWeek: []string{entry.DayOfWeek.ValueString()},
					StartHour:       entry.StartHour.ValueInt64Pointer(),
					StartMinute:     entry.StartMinute.ValueInt64Pointer(),
					DurationMinutes: util.DurationUnitsPtr(entry.Duration, time.Minute),
					Name:            new(entry.Name.ValueString()),
				})
			}
			p.ScheduleWithDuration = ui.SetSlice(schedule)
			p.ScheduleEnabled = ui.Set(len(schedule) > 0)
			return diags
		},
		Read: func(_ context.Context, sdk *ui.WLAN, _ resourcekit.Received[wlanKitModel], model *wlanKitModel) diag.Diagnostics {
			return wlanScheduleFromSDK(sdk, model)
		},
	}
}

func wlanScheduleFromSDK(sdk *ui.WLAN, model *wlanKitModel) diag.Diagnostics {
	var diags diag.Diagnostics
	elementType := types.ObjectType{AttrTypes: wlanScheduleModel{}.AttributeTypes()}
	if len(sdk.ScheduleWithDuration) == 0 {
		model.Schedule = types.ListNull(elementType)
		return diags
	}
	var values []attr.Value
	for _, entry := range sdk.ScheduleWithDuration {
		for _, day := range entry.StartDaysOfWeek {
			object, d := types.ObjectValue(wlanScheduleModel{}.AttributeTypes(), map[string]attr.Value{
				"day_of_week":  types.StringValue(day),
				"start_hour":   types.Int64PointerValue(entry.StartHour),
				"start_minute": types.Int64PointerValue(entry.StartMinute),
				"duration":     util.DurationPtrValue(entry.DurationMinutes, time.Minute),
				"name":         types.StringValue(util.OrZero(entry.Name)),
			})
			diags.Append(d...)
			values = append(values, object)
		}
	}
	list, d := types.ListValue(elementType, values)
	diags.Append(d...)
	model.Schedule = list
	return diags
}

func wlanPrefetch(client *ui.ApiClient) func(context.Context, string) (any, diag.Diagnostics) {
	return func(ctx context.Context, site string) (any, diag.Diagnostics) {
		var diags diag.Diagnostics
		apGroups, err := client.ListAPGroup(ctx, site)
		if err != nil {
			diags.AddError("Error Listing AP Groups", "Could not list AP groups: "+resourcekit.DiagErrorText(err))
			return nil, diags
		}
		return wlanPrefetched{apGroups: apGroups}, diags
	}
}

// wlanDerivedField writes the members no attribute holds.
func wlanDerivedField() wlanCustomField {
	return wlanCustomField{
		Wires: []string{"name_combine_enabled", "minrate_ng_enabled", "minrate_na_enabled"},
		Write: func(_ context.Context, c resourcekit.Change[wlanKitModel], p *ui.WLANPatch) diag.Diagnostics {
			p.NameCombineEnabled = ui.Set(true)
			// The controller keeps the rate of a switch that is off, so an update
			// leaves alone the switch of a rate the configuration never set.
			if c.Prior == nil || !c.Config.MinimumDataRate2GKbps.IsNull() {
				p.MinrateNgEnabled = ui.Set(c.Next.MinimumDataRate2GKbps.ValueInt64() > 0)
			}
			if c.Prior == nil || !c.Config.MinimumDataRate5GKbps.IsNull() {
				p.MinrateNaEnabled = ui.Set(c.Next.MinimumDataRate5GKbps.ValueInt64() > 0)
			}
			return nil
		},
	}
}

// wlanBandField derives wlan_band from wlan_bands on a write, and reads an
// empty one as "both".
func wlanBandField() wlanCustomField {
	return wlanCustomField{
		Wires: []string{"wlan_band"},
		Write: func(ctx context.Context, c resourcekit.Change[wlanKitModel], p *ui.WLANPatch) diag.Diagnostics {
			if c.Next.WLANBands.IsNull() || c.Next.WLANBands.IsUnknown() {
				return nil
			}
			var bands []string
			diags := c.Next.WLANBands.ElementsAs(ctx, &bands, false)
			has2g, has5g := slices.Contains(bands, "2g"), slices.Contains(bands, "5g")
			switch {
			case has2g && has5g:
				p.WLANBand = ui.Set("both")
			case has2g:
				p.WLANBand = ui.Set("2g")
			case has5g:
				p.WLANBand = ui.Set("5g")
			}
			return diags
		},
		Read: func(_ context.Context, sdk *ui.WLAN, _ resourcekit.Received[wlanKitModel], model *wlanKitModel) diag.Diagnostics {
			model.WLANBand = types.StringValue(cmp.Or(util.OrZero(sdk.WLANBand), "both"))
			return nil
		},
	}
}

// wlanDefaultAPGroup names an AP group on create: a UDM SE requires one even
// when ap_group_mode is "all".
func wlanDefaultAPGroup(_ context.Context, c resourcekit.Change[wlanKitModel], p *ui.WLANPatch) diag.Diagnostics {
	chosen, _ := p.ApGroupIDs.Get()
	groups, _ := c.Prefetched.(wlanPrefetched)
	if c.Prior != nil || len(chosen) > 0 || len(groups.apGroups) == 0 || c.Next.APGroupMode.ValueString() != "all" {
		return nil
	}
	at := slices.IndexFunc(groups.apGroups, func(g ui.APGroup) bool { return g.HiddenID == "default" })
	p.ApGroupIDs = ui.SetSlice([]string{groups.apGroups[max(at, 0)].ID})
	return nil
}

func wlanReadPrivatePresharedKeys(
	ctx context.Context, sdk *ui.WLAN, in resourcekit.Received[wlanKitModel], model *wlanKitModel,
) diag.Diagnostics {
	keys, diags := wlanPrivatePresharedKeysState(ctx, sdk, in.Known.PrivatePresharedKeys)
	model.PrivatePresharedKeys = keys
	return diags
}

// wlanPrivatePresharedKeysState decides whether private_preshared_keys should
// keep the prior state or take the controller's response.
//
// A password UniFi omits on an otherwise-matching entry is not a valid
// changed password -- the schema requires 8 to 255 characters, so an entry
// with none is redaction, not clearance. Matching visible passwords first
// keeps a duplicate network binding unambiguous.
func wlanPrivatePresharedKeysState(
	ctx context.Context,
	wlan *ui.WLAN,
	prior types.List,
) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	ppskType := types.ObjectType{AttrTypes: wlanPrivatePresharedKeysAttrTypes}

	// Disabled PPSK, or an absent list, has no key state to preserve.
	if !util.OrZero(wlan.PrivatePresharedKeysEnabled) || len(wlan.PrivatePresharedKeys) == 0 {
		return types.ListNull(ppskType), diags
	}

	values := make([]wlanPrivatePresharedKeysModel, len(wlan.PrivatePresharedKeys))
	for i, key := range wlan.PrivatePresharedKeys {
		values[i] = wlanPrivatePresharedKeysModel{
			NetworkID: types.StringValue(util.OrZero(key.NetworkID)),
			Password:  types.StringValue(util.OrZero(key.Password)),
		}
	}
	remote, d := types.ListValueFrom(ctx, ppskType, values)
	diags.Append(d...)
	if prior.IsNull() || prior.IsUnknown() || len(values) != len(prior.Elements()) {
		return remote, diags
	}

	var keys []wlanPrivatePresharedKeysModel
	diags.Append(prior.ElementsAs(ctx, &keys, false)...)
	if diags.HasError() {
		return remote, diags
	}

	matched := make([]bool, len(keys))
	match := func(current ui.WLANPrivatePresharedKeys) bool {
		for i, old := range keys {
			if matched[i] || old.NetworkID.ValueString() != util.OrZero(current.NetworkID) {
				continue
			}
			if util.OrZero(current.Password) != "" && old.Password.ValueString() != util.OrZero(current.Password) {
				continue
			}
			matched[i] = true
			return true
		}
		return false
	}

	// Match visible passwords first, so an omitted password cannot consume the
	// binding a visible one needs.
	for _, current := range wlan.PrivatePresharedKeys {
		if util.OrZero(current.Password) != "" && !match(current) {
			return remote, diags
		}
	}
	for _, current := range wlan.PrivatePresharedKeys {
		if util.OrZero(current.Password) == "" && !match(current) {
			return remote, diags
		}
	}

	return prior, diags
}

// The model stays hand-written: Schema injects passphrase_wo (a write-only
// attribute the generated schema does not carry), and the framework
// requires the model to cover it.
type wlanKitModel struct {
	ID                          types.String `tfsdk:"id"`
	Site                        types.String `tfsdk:"site"`
	Name                        types.String `tfsdk:"name"`
	NetworkID                   types.String `tfsdk:"network_id"`
	UserGroupID                 types.String `tfsdk:"user_group_id"`
	Security                    types.String `tfsdk:"security"`
	WPA3Support                 types.Bool   `tfsdk:"wpa3_support"`
	WPA3Transition              types.Bool   `tfsdk:"wpa3_transition"`
	PMFMode                     types.String `tfsdk:"pmf_mode"`
	Passphrase                  types.String `tfsdk:"passphrase"`
	PassphraseWO                types.String `tfsdk:"passphrase_wo"`
	PassphraseWOVersion         types.Int64  `tfsdk:"passphrase_wo_version"`
	HideSSID                    types.Bool   `tfsdk:"hide_ssid"`
	IsGuest                     types.Bool   `tfsdk:"is_guest"`
	Enabled                     types.Bool   `tfsdk:"enabled"`
	APGroupIDs                  types.Set    `tfsdk:"ap_group_ids"`
	APGroupMode                 types.String `tfsdk:"ap_group_mode"`
	VLANEnabled                 types.Bool   `tfsdk:"vlan_enabled"`
	VLAN                        types.Int64  `tfsdk:"vlan"`
	WLANBand                    types.String `tfsdk:"wlan_band"`
	WLANBands                   types.Set    `tfsdk:"wlan_bands"`
	MulticastEnhance            types.Bool   `tfsdk:"multicast_enhance"`
	MACFilter                   types.Object `tfsdk:"mac_filter"`
	PrivatePresharedKeysEnabled types.Bool   `tfsdk:"private_preshared_keys_enabled"`
	PrivatePresharedKeys        types.List   `tfsdk:"private_preshared_keys"`
	RADIUSProfileID             types.String `tfsdk:"radius_profile_id"`
	NasIdentifierType           types.String `tfsdk:"nas_identifier_type"`
	Schedule                    types.List   `tfsdk:"schedule"`
	No2ghzOUI                   types.Bool   `tfsdk:"no2ghz_oui"`
	L2Isolation                 types.Bool   `tfsdk:"l2_isolation"`
	ProxyARP                    types.Bool   `tfsdk:"proxy_arp"`
	BssTransition               types.Bool   `tfsdk:"bss_transition"`
	Uapsd                       types.Bool   `tfsdk:"uapsd"`
	FastRoamingEnabled          types.Bool   `tfsdk:"fast_roaming_enabled"`
	MinimumDataRate2GKbps       types.Int64  `tfsdk:"minimum_data_rate_2g_kbps"`
	MinimumDataRate5GKbps       types.Int64  `tfsdk:"minimum_data_rate_5g_kbps"`
	MinrateSettingPreference    types.String `tfsdk:"minrate_setting_preference"`
	RoamingAssistantNaEnabled   types.Bool   `tfsdk:"roaming_assistant_na_enabled"`
	RoamingAssistantNaRssi      types.Int64  `tfsdk:"roaming_assistant_na_rssi"`
	RoamingAssistant6EEnabled   types.Bool   `tfsdk:"roaming_assistant_6e_enabled"`
	RoamingAssistant6ERssi      types.Int64  `tfsdk:"roaming_assistant_6e_rssi"`

	// Security / encryption
	WPAMode types.String `tfsdk:"wpa_mode"`
	WPAEnc  types.String `tfsdk:"wpa_enc"`

	// DTIM
	DtimMode types.String `tfsdk:"dtim_mode"`
	DtimNg   types.Int64  `tfsdk:"dtim_ng"`
	DtimNa   types.Int64  `tfsdk:"dtim_na"`
	Dtim6E   types.Int64  `tfsdk:"dtim_6e"`

	// Misc toggles
	GroupRekey           types.Int64 `tfsdk:"group_rekey"`
	IappEnabled          types.Bool  `tfsdk:"iapp_enabled"`
	WPA3FastRoaming      types.Bool  `tfsdk:"wpa3_fast_roaming"`
	WPA3Enhanced192      types.Bool  `tfsdk:"wpa3_enhanced_192"`
	RADIUSMACAuthEnabled types.Bool  `tfsdk:"radius_mac_auth_enabled"`
	EnhancedIot          types.Bool  `tfsdk:"enhanced_iot"`
	Hotspot2confEnabled  types.Bool  `tfsdk:"hotspot2conf_enabled"`
	MloEnabled           types.Bool  `tfsdk:"mlo_enabled"`
	BcFilterList         types.Set   `tfsdk:"bc_filter_list"`

	Timeouts timeouts.Value `tfsdk:"timeouts"`
}

func wlanKitSpec() resourcekit.Spec[wlanKitModel, ui.WLAN] {
	return resourcekit.Spec[wlanKitModel, ui.WLAN]{
		TypeName:    "wlan",
		Subject:     "WLAN",
		New:         func() *ui.WLAN { return &ui.WLAN{} },
		ID:          func(m *wlanKitModel) *types.String { return &m.ID },
		Site:        func(m *wlanKitModel) *types.String { return &m.Site },
		Timeouts:    func(m *wlanKitModel) *timeouts.Value { return &m.Timeouts },
		ElementKeys: map[string][]string{"private_preshared_keys": {"network_id"}},
		// The documented import handle is the bare SSID; see Spec.Name.
		Name:   func(m *wlanKitModel) *types.String { return &m.Name },
		IDWire: "_id",
		Patch:  wlanPatchBackend(nil),
		Fields: resourcekit.Override(wlanGenFields(), []resourcekit.Field[wlanKitModel, ui.WLAN]{
			resourcekit.SecretField[wlanKitModel, ui.WLAN, ui.WLANPatch]{
				Wire:      "x_passphrase",
				Model:     func(m *wlanKitModel) *types.String { return &m.Passphrase },
				WriteOnly: func(m *wlanKitModel) *types.String { return &m.PassphraseWO },
				SDK:       func(s *ui.WLAN) **string { return &s.Passphrase },
				Patch:     func(p *ui.WLANPatch) *ui.Opt[string] { return &p.Passphrase },
				Version:   func(m *wlanKitModel) *types.Int64 { return &m.PassphraseWOVersion },
				InUse:     func(s *ui.WLAN) bool { return util.OrZero(s.Security) == "wpapsk" },
				Needs:     func(m *wlanKitModel) bool { return m.Security.ValueString() == "wpapsk" },
			},
			resourcekit.Extend(resourcekit.PatchedSlice(
				resourcekit.StringSetField[wlanKitModel, ui.WLAN]{
					Wire:  "ap_group_ids",
					Model: func(m *wlanKitModel) *types.Set { return &m.APGroupIDs },
					SDK:   func(s *ui.WLAN) *[]string { return &s.ApGroupIDs },
					Elide: resourcekit.KeepZero,
				}, func(p *ui.WLANPatch) *ui.OptSlice[string] { return &p.ApGroupIDs }), wlanDefaultAPGroup, nil),
			wlanDerivedField(),
			// The controller turns a missing iapp_enabled on, so it is not a false.
			resourcekit.Patched(resourcekit.BoolPtrField[wlanKitModel, ui.WLAN]{
				Wire:  "iapp_enabled",
				Model: func(m *wlanKitModel) *types.Bool { return &m.IappEnabled },
				SDK:   func(s *ui.WLAN) **bool { return &s.IappEnabled },
			}, func(p *ui.WLANPatch) *ui.Opt[bool] { return &p.IappEnabled }),
			wlanBandField(),
			wlanMacFilterField(),
			wlanScheduleField(),
			// OmitZero: the controller refuses a zero rate with InvalidRate, and
			// the SDK's constraint table does not say so.
			resourcekit.Patched(resourcekit.Int64PtrField[wlanKitModel, ui.WLAN]{
				Wire:     "minrate_ng_data_rate_kbps",
				Model:    func(m *wlanKitModel) *types.Int64 { return &m.MinimumDataRate2GKbps },
				SDK:      func(s *ui.WLAN) **int64 { return &s.MinrateNgDataRateKbps },
				OmitZero: true,
			}, func(p *ui.WLANPatch) *ui.Opt[int64] { return &p.MinrateNgDataRateKbps }),
			resourcekit.Patched(resourcekit.Int64PtrField[wlanKitModel, ui.WLAN]{
				Wire:     "minrate_na_data_rate_kbps",
				Model:    func(m *wlanKitModel) *types.Int64 { return &m.MinimumDataRate5GKbps },
				SDK:      func(s *ui.WLAN) **int64 { return &s.MinrateNaDataRateKbps },
				OmitZero: true,
			}, func(p *ui.WLANPatch) *ui.Opt[int64] { return &p.MinrateNaDataRateKbps }),
			// The controller can reorder the keys and withhold their passwords,
			// so the answer is read against the known list.
			resourcekit.Extend(resourcekit.PatchedSlice(resourcekit.ObjectListField[wlanKitModel, ui.WLAN, ui.WLANPrivatePresharedKeys]{
				Wire:      "private_preshared_keys",
				Model:     func(m *wlanKitModel) *types.List { return &m.PrivatePresharedKeys },
				SDK:       func(s *ui.WLAN) *[]ui.WLANPrivatePresharedKeys { return &s.PrivatePresharedKeys },
				AttrTypes: wlanPrivatePresharedKeysAttrTypes,
				Elide:     resourcekit.NullZero,
				Encode: func(ctx context.Context, object types.Object) (ui.WLANPrivatePresharedKeys, diag.Diagnostics) {
					var diags diag.Diagnostics
					var element wlanPrivatePresharedKeysModel
					diags.Append(object.As(ctx, &element, basetypes.ObjectAsOptions{})...)
					return ui.WLANPrivatePresharedKeys{
						NetworkID: new(element.NetworkID.ValueString()),
						Password:  new(element.Password.ValueString()),
					}, diags
				},
				Decode: func(ctx context.Context, element ui.WLANPrivatePresharedKeys) (types.Object, diag.Diagnostics) {
					return types.ObjectValueFrom(ctx, wlanPrivatePresharedKeysAttrTypes, wlanPrivatePresharedKeysModel{
						NetworkID: types.StringValue(util.OrZero(element.NetworkID)),
						Password:  types.StringValue(util.OrZero(element.Password)),
					})
				},
			}, func(p *ui.WLANPatch) *ui.OptSlice[ui.WLANPrivatePresharedKeys] { return &p.PrivatePresharedKeys }),
				nil, wlanReadPrivatePresharedKeys),
		}),
		// Seeded here as well as in wlanKitBackend, because Configure binds the
		// real Backend and a unit test calling ToModel on an unconfigured spec
		// would otherwise dereference nil.
		Backend: resourcekit.Backend[ui.WLAN]{
			GetID: func(s *ui.WLAN) string { return s.ID },
		},
	}
}

func wlanKitSchema() resourcekit.SchemaSpec {
	return resourcekit.SchemaSpec{
		Resource:        resource_wlan.WlanResourceSchema,
		Timeouts:        timeouts.Opts{Create: true, Read: true, Update: true, Delete: true},
		Version:         3,
		IdentityVersion: 3,
		Rewrite:         communityWLAN,
	}
}

func wlanKitList() resourcekit.ListSpec[ui.WLAN] {
	return resourcekit.ListSpec[ui.WLAN]{
		ConfigSchema: resourcekit.ListSchema("WLANs", []string{"name", "enabled"}),
		DisplayName: func(s *ui.WLAN) string {
			if util.OrZero(s.Name) != "" {
				return util.OrZero(s.Name)
			}
			return s.ID
		},
		Filters: map[string]func(*ui.WLAN) string{
			"name": func(s *ui.WLAN) string { return util.OrZero(s.Name) },
			"enabled": func(s *ui.WLAN) string {
				if util.OrZero(s.Enabled) {
					return "true"
				}
				return "false"
			},
		},
	}
}

func wlanKitBackend(client *ui.ApiClient) resourcekit.Backend[ui.WLAN] {
	return resourcekit.Backend[ui.WLAN]{
		Read: func(ctx context.Context, site, id string) (*ui.WLAN, error) {
			return client.GetWLAN(ctx, site, id)
		},
		ReadByName: func(ctx context.Context, site, name string) (*ui.WLAN, error) {
			wlans, err := client.ListWLAN(ctx, site)
			if err != nil {
				return nil, err
			}
			return onlyNamed(wlans, "WLAN", "WLANs", name,
				func(s *ui.WLAN) *string { return s.Name }, func(s *ui.WLAN) string { return s.ID })
		},
		Delete: func(ctx context.Context, site, id string) error {
			return client.DeleteWLAN(ctx, site, id)
		},
		List: func(ctx context.Context, site string) ([]ui.WLAN, error) {
			return client.ListWLAN(ctx, site)
		},
		GetID: func(s *ui.WLAN) string { return s.ID },
	}
}

func wlanPatchBackend(client *ui.ApiClient) resourcekit.Patcher[wlanKitModel, ui.WLAN] {
	return resourcekit.PatchBackend[wlanKitModel, ui.WLAN, ui.WLANPatch]{
		Create: resourcekit.CreateFrom[wlanKitModel, ui.WLAN, ui.WLANPatch](client.CreateWLAN),
		Patch: keepingV1(client, "wlanconf", client.PatchWLAN, client.GetWLAN, keepRules{
			"private_preshared_keys": {by: "networkconf_id"},
			"schedule_with_duration": {by: "start_days_of_week start_hour start_minute"},
		}),
		Together: [][]string{
			{"schedule_with_duration", "schedule_enabled"},
			{"minrate_ng_data_rate_kbps", "minrate_ng_enabled"},
			{"minrate_na_data_rate_kbps", "minrate_na_enabled"},
		},
	}
}

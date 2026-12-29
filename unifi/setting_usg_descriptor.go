package unifi

// The usg section descriptor: replaces the hand-written writeUSGSection /
// readUSGSection (setting_sections.go) and their usgModelToSetting /
// usgSettingToModel / usgGeoModelToSetting / writeUsgGeo / usgGeoConfigured
// helpers (deleted from setting_resource.go). The model type and
// attribute-type map moved here too, from setting_resource.go:
// descriptor_mapping_test.go's loadDescriptors reads a descriptor's model
// tags from the same file the Spec literal is in. See
// setting_mgmt_descriptor.go for the shape every section descriptor
// follows, and setting_radius_descriptor.go for the DurationField/
// DurationPtrField precedent this file's twelve timeout fields use.
//
// usg is the first section with a second document. UniFi Network 10.x split
// geo_ip_filtering_* off the `usg` setting into its own `usg_geo` setting
// (settings.UsgGeo, nested one level under IPFiltering). usgGeoKitSpec's
// four Fields address settings.SettingUsgGeoIPFiltering directly, not
// settings.UsgGeo itself: resourcekit.WireNameProblems (jsonOffsets) reads
// only one struct level, so a Field's SDK accessor has to land on a real
// top-level json tag of its own S, and UsgGeo's only top-level tag is
// `ip_filtering` -- its own four members aren't reachable that way. They
// aren't an ObjectField either: that kind needs one types.Object on the
// model, and the schema has four flat sibling attributes
// (geo_ip_filtering_block etc), not one nested object. usgGeoKitBackend
// bridges the two: it reads and writes through settings.UsgGeo (the type
// that actually satisfies settings.Setting), overlaying only the masked
// sub-fields onto whatever the controller already holds before writing the
// whole ip_filtering object back -- the same read-modify-write shape the
// deleted usgGeoModelToSetting/writeUsgGeo used, now scoped to exactly what
// the mask named instead of every field the model declared.
//
// setting_usg.mapping.json declares geo_ip_filtering_block etc managed
// under the same "unifi_setting.usg" surface as usgKitSpec's other 33
// attributes -- Task 2c's generator has no way to record that four of a
// section's managed fields come from a different SDK struct
// (structural_source in the policy input is dropped from the compiled
// mapping). usgGeoKitSpec therefore carries no TypeName: a Spec literal
// with none is excluded from loadDescriptors' own registration
// (descriptor_mapping_test.go's `if desc.TypeName != ""` guard), which is
// what keeps it from needing a setting_usg_geo.mapping.json that does not
// exist and must not be hand-authored. usgKitSpec's own MappedElsewhere
// records the other half: those four wires are real, just carried by this
// sibling document instead of a Fields entry on the primary. The geo Spec's
// own fields are what
// TestEverySettingSectionPassesTheConformanceInstruments/usg_geo and the
// rest of this file's own tests actually verify.

import (
	"context"
	"errors"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
)

// usgKitSpec maps every non-geo attribute of the generated usg schema
// (resource_setting/setting_resource_gen.go's "usg" SingleNestedAttribute)
// onto settings.Usg. Elide judgments follow resourcekit.ElideProblems'
// schema-driven rule, not a transcription of the old usgSettingToModel:
// mss_clamp (OneOf), timeout_setting_preference (OneOf) and
// upnp_wan_interface (RegexMatches `WAN[2-9]?`) each gained an SDK-derived
// validator that rejects "", so they want NullZero. This is a real
// behaviour change, not just a descriptor correction: usgAfterReceive's own
// stringOrNull only nulls these on the *unconfigured* path (prior null or
// unknown); for a configured prior it passes the model value through
// unchanged, so a configured attribute whose controller read comes back ""
// now surfaces as null rather than "" -- the intended, acknowledgeable
// diff, not a no-op. icmp_timeout and the eleven other Duration fields
// carry a CustomType, which routes ElideProblems' zeroIsRejected through a
// check this field kind never triggers, so they want KeepZero regardless of
// any validator. geo_ip_filtering_block/countries/enabled/traffic_direction
// aren't Fields here at all -- see usgGeoKitSpec and this file's own top
// comment.
func usgKitSpec() resourcekit.Spec[settingUsgModel, settings.Usg] {
	return resourcekit.Spec[settingUsgModel, settings.Usg]{
		TypeName: "setting_usg",
		Subject:  "USG Setting",
		New:      func() *settings.Usg { return &settings.Usg{} },
		// setting_usg.mapping.json declares these four managed under this
		// same surface; usgGeoKitSpec (no TypeName of its own) is the Spec
		// that actually carries and verifies them.
		MappedElsewhere: []string{"action", "countries", "enabled", "traffic_direction"},
		Fields: resourcekit.Override(settingUsgGenFields(), []resourcekit.Field[settingUsgModel, settings.Usg]{
			resourcekit.ObjectField[settingUsgModel, settings.Usg, settings.SettingUsgDNSVerification]{
				Wire:      "dns_verification",
				Model:     func(m *settingUsgModel) *types.Object { return &m.DNSVerification },
				SDK:       func(s *settings.Usg) **settings.SettingUsgDNSVerification { return &s.DNSVerification },
				AttrTypes: usgDnsVerificationAttrTypes,
				Encode:    dnsVerificationEncode,
				Decode:    dnsVerificationDecode,
				Elide:     resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "icmp_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.ICMPTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.ICMPTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "other_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.OtherTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.OtherTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_close_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPCloseTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPCloseTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_close_wait_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPCloseWaitTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPCloseWaitTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_established_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPEstablishedTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPEstablishedTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_fin_wait_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPFinWaitTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPFinWaitTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_last_ack_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPLastAckTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPLastAckTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_syn_recv_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPSynRecvTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPSynRecvTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_syn_sent_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPSynSentTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPSynSentTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "tcp_time_wait_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.TCPTimeWaitTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.TCPTimeWaitTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "udp_other_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.UDPOtherTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.UDPOtherTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
			resourcekit.DurationField[settingUsgModel, settings.Usg]{
				Wire:  "udp_stream_timeout",
				Model: func(m *settingUsgModel) *timetypes.GoDuration { return &m.UDPStreamTimeout },
				SDK:   func(s *settings.Usg) *int64 { return &s.UDPStreamTimeout },
				Units: time.Second,
				Elide: resourcekit.KeepZero,
			},
		}),
	}
}

func dnsVerificationEncode(
	ctx context.Context, object types.Object,
) (*settings.SettingUsgDNSVerification, diag.Diagnostics) {
	var model usgDnsVerificationModel
	diags := object.As(ctx, &model, basetypes.ObjectAsOptions{})
	return &settings.SettingUsgDNSVerification{
		Domain:             model.Domain.ValueString(),
		PrimaryDNSServer:   model.PrimaryDNSServer.ValueString(),
		SecondaryDNSServer: model.SecondaryDNSServer.ValueString(),
		SettingPreference:  model.SettingPreference.ValueString(),
	}, diags
}

func dnsVerificationDecode(
	ctx context.Context, sdk *settings.SettingUsgDNSVerification,
) (types.Object, diag.Diagnostics) {
	return types.ObjectValueFrom(ctx, usgDnsVerificationAttrTypes, usgDnsVerificationModel{
		Domain:             types.StringValue(sdk.Domain),
		PrimaryDNSServer:   types.StringValue(sdk.PrimaryDNSServer),
		SecondaryDNSServer: types.StringValue(sdk.SecondaryDNSServer),
		SettingPreference:  types.StringValue(sdk.SettingPreference),
	})
}

// usgAfterReceive reproduces the deleted usgSettingToModel: every one of
// usg's thirty-seven attributes -- the thirty-three usgKitSpec maps plus the
// four geo_ip_filtering_* ones usgGeoKitSpec's own document already
// hydrated into this same shared model by the time this runs -- is
// plan-conditioned: null unless the practitioner's own config (prior) set
// it, so an unmanaged usg attribute never drifts. Run from both Write and
// Read (SpecSection's own contract), and on both paths after every document
// has written or read, never before: usgGeoKitDocument's own response
// merge (spec.ToModel, run over all four geo fields regardless of which the
// plan set) would otherwise re-hydrate a geo field this hook had already
// nulled, on Write, or leave Read's own prior wrongly non-null for a field
// the plan never named.
func usgAfterReceive(
	_ context.Context, _ *settings.Usg, model *settingUsgModel, prior settingUsgModel,
) diag.Diagnostics {
	boolOrNull := func(priorValue, modelValue types.Bool) types.Bool {
		if priorValue.IsNull() || priorValue.IsUnknown() {
			return types.BoolNull()
		}
		return modelValue
	}
	stringOrNull := func(priorValue, modelValue types.String) types.String {
		if priorValue.IsNull() || priorValue.IsUnknown() {
			return types.StringNull()
		}
		return modelValue
	}
	durationOrNull := func(priorValue, modelValue timetypes.GoDuration) timetypes.GoDuration {
		if priorValue.IsNull() || priorValue.IsUnknown() {
			return timetypes.NewGoDurationNull()
		}
		return modelValue
	}

	model.BroadcastPing = boolOrNull(prior.BroadcastPing, model.BroadcastPing)
	model.FtpModule = boolOrNull(prior.FtpModule, model.FtpModule)
	model.GeoIPFilteringEnabled = boolOrNull(prior.GeoIPFilteringEnabled, model.GeoIPFilteringEnabled)
	model.GreModule = boolOrNull(prior.GreModule, model.GreModule)
	model.H323Module = boolOrNull(prior.H323Module, model.H323Module)
	model.OffloadAccounting = boolOrNull(prior.OffloadAccounting, model.OffloadAccounting)
	model.OffloadL2Blocking = boolOrNull(prior.OffloadL2Blocking, model.OffloadL2Blocking)
	model.OffloadSch = boolOrNull(prior.OffloadSch, model.OffloadSch)
	model.PptpModule = boolOrNull(prior.PptpModule, model.PptpModule)
	model.ReceiveRedirects = boolOrNull(prior.ReceiveRedirects, model.ReceiveRedirects)
	model.SendRedirects = boolOrNull(prior.SendRedirects, model.SendRedirects)
	model.SipModule = boolOrNull(prior.SipModule, model.SipModule)
	model.SynCookies = boolOrNull(prior.SynCookies, model.SynCookies)
	model.TFTPModule = boolOrNull(prior.TFTPModule, model.TFTPModule)
	model.UnbindWANMonitors = boolOrNull(prior.UnbindWANMonitors, model.UnbindWANMonitors)
	model.UPnPEnabled = boolOrNull(prior.UPnPEnabled, model.UPnPEnabled)
	model.UPnPNATPmpEnabled = boolOrNull(prior.UPnPNATPmpEnabled, model.UPnPNATPmpEnabled)
	model.UPnPSecureMode = boolOrNull(prior.UPnPSecureMode, model.UPnPSecureMode)

	model.GeoIPFilteringBlock = stringOrNull(prior.GeoIPFilteringBlock, model.GeoIPFilteringBlock)
	model.GeoIPFilteringCountries = stringOrNull(prior.GeoIPFilteringCountries, model.GeoIPFilteringCountries)
	model.GeoIPFilteringTrafficDirection = stringOrNull(
		prior.GeoIPFilteringTrafficDirection, model.GeoIPFilteringTrafficDirection)
	model.MssClamp = stringOrNull(prior.MssClamp, model.MssClamp)
	model.TimeoutSettingPreference = stringOrNull(prior.TimeoutSettingPreference, model.TimeoutSettingPreference)
	model.UPnPWANInterface = stringOrNull(prior.UPnPWANInterface, model.UPnPWANInterface)

	model.ICMPTimeout = durationOrNull(prior.ICMPTimeout, model.ICMPTimeout)
	model.OtherTimeout = durationOrNull(prior.OtherTimeout, model.OtherTimeout)
	model.TCPCloseTimeout = durationOrNull(prior.TCPCloseTimeout, model.TCPCloseTimeout)
	model.TCPCloseWaitTimeout = durationOrNull(prior.TCPCloseWaitTimeout, model.TCPCloseWaitTimeout)
	model.TCPEstablishedTimeout = durationOrNull(prior.TCPEstablishedTimeout, model.TCPEstablishedTimeout)
	model.TCPFinWaitTimeout = durationOrNull(prior.TCPFinWaitTimeout, model.TCPFinWaitTimeout)
	model.TCPLastAckTimeout = durationOrNull(prior.TCPLastAckTimeout, model.TCPLastAckTimeout)
	model.TCPSynRecvTimeout = durationOrNull(prior.TCPSynRecvTimeout, model.TCPSynRecvTimeout)
	model.TCPSynSentTimeout = durationOrNull(prior.TCPSynSentTimeout, model.TCPSynSentTimeout)
	model.TCPTimeWaitTimeout = durationOrNull(prior.TCPTimeWaitTimeout, model.TCPTimeWaitTimeout)
	model.UDPOtherTimeout = durationOrNull(prior.UDPOtherTimeout, model.UDPOtherTimeout)
	model.UDPStreamTimeout = durationOrNull(prior.UDPStreamTimeout, model.UDPStreamTimeout)

	if prior.DNSVerification.IsNull() || prior.DNSVerification.IsUnknown() {
		model.DNSVerification = types.ObjectNull(usgDnsVerificationAttrTypes)
	}

	return nil
}

// usgGeoNestedSchema is the subset of usg's own nested schema that
// usgGeoKitSpec maps: resourcekit's conformance checks compare a Spec
// against exactly the schema.Schema it owns, and usg_geo owns four of usg's
// thirty-seven attributes, not the whole SingleNestedAttribute. Keyed by
// terraform name (geo_ip_filtering_block, ...), matching what
// ElideProblems/ZeroReadProblems look up off the model's own tfsdk tags --
// not usgGeoKitSpec's Wire values, which are the SDK's names (action, ...).
func usgGeoNestedSchema(ctx context.Context) schema.Schema {
	usg := usgNestedSchema(ctx)
	attrs := map[string]schema.Attribute{}
	for _, name := range []string{
		"geo_ip_filtering_block",
		"geo_ip_filtering_countries",
		"geo_ip_filtering_enabled",
		"geo_ip_filtering_traffic_direction",
	} {
		attrs[name] = usg.Attributes[name]
	}
	return schema.Schema{Attributes: attrs}
}

// usgKitBackend binds usgKitSpec to a client: Read is GetSetting[*Usg],
// UpdateFields is the masked UpdateSettingFields -- naming only the fields
// the plan set instead of the read-modify-write whole-document PUT
// writeUSGSection used. This is also what retires
// Test_usgForceEmittedFieldCountIsPinned's own worry: the 23 fields
// settings.Usg force-emits (no omitempty) never enter a masked write's body
// unless the plan actually named them, so unlike the deleted
// usgModelToSetting, no base object is needed to protect them --
// TestUsgSpecMasksOnlyTheFieldsThePlanSet pins this directly.
func usgKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.Usg] {
	return resourcekit.Backend[settings.Usg]{
		Read: func(ctx context.Context, site, _ string) (*settings.Usg, error) {
			_, usg, err := ui.GetSetting[*settings.Usg](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return usg, nil
		},
		UpdateFields: func(
			ctx context.Context, site string, in *settings.Usg, fields ...string,
		) (*settings.Usg, error) {
			if err := client.UpdateSettingFields(ctx, site, in, fields...); err != nil {
				return nil, err
			}
			return in, nil
		},
	}
}

// usgGeoKitSpec maps usg's four geo_ip_filtering_* attributes onto
// settings.SettingUsgGeoIPFiltering directly -- see this file's own top
// comment for why S is the nested struct rather than settings.UsgGeo
// itself, and why this carries no TypeName. action's OneOf("block","allow")
// and traffic_direction's OneOf("both","ingress","egress") reject "", so
// they want NullZero; countries' RegexMatches accepts "" (both groups of
// `^([A-Z]{2})?(,[A-Z]{2}){0,149}$` are optional), so it wants KeepZero,
// same as usgKitSpec's own no-validator strings; enabled is a plain bool,
// which carries no Elide at all.
func usgGeoKitSpec() resourcekit.Spec[settingUsgModel, settings.SettingUsgGeoIPFiltering] {
	return resourcekit.Spec[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
		Subject: "USG Geo Setting",
		New:     func() *settings.SettingUsgGeoIPFiltering { return &settings.SettingUsgGeoIPFiltering{} },
		Fields: []resourcekit.Field[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
			resourcekit.StringField[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
				Wire:  "action",
				Model: func(m *settingUsgModel) *types.String { return &m.GeoIPFilteringBlock },
				SDK:   func(s *settings.SettingUsgGeoIPFiltering) *string { return &s.Action },
				Elide: resourcekit.NullZero,
			},
			resourcekit.StringField[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
				Wire:  "countries",
				Model: func(m *settingUsgModel) *types.String { return &m.GeoIPFilteringCountries },
				SDK:   func(s *settings.SettingUsgGeoIPFiltering) *string { return &s.Countries },
				Elide: resourcekit.KeepZero,
			},
			resourcekit.BoolField[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
				Wire:  "enabled",
				Model: func(m *settingUsgModel) *types.Bool { return &m.GeoIPFilteringEnabled },
				SDK:   func(s *settings.SettingUsgGeoIPFiltering) *bool { return &s.Enabled },
			},
			resourcekit.StringField[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
				Wire:  "traffic_direction",
				Model: func(m *settingUsgModel) *types.String { return &m.GeoIPFilteringTrafficDirection },
				SDK:   func(s *settings.SettingUsgGeoIPFiltering) *string { return &s.TrafficDirection },
				Elide: resourcekit.NullZero,
			},
		},
	}
}

// usgGeoKitBackend bridges settings.SettingUsgGeoIPFiltering (what
// usgGeoKitSpec's Fields address) to settings.UsgGeo (the type that
// actually satisfies settings.Setting, so it's the one GetSetting and
// UpdateSetting can read and write). UpdateFields reads the controller's
// current usg_geo first -- absent is normal pre-configuration, not an
// error, the same tolerance the deleted writeUsgGeo gave it -- and overlays
// only the masked sub-fields onto it before writing the whole ip_filtering
// object back: ip_filtering has no wire of its own below the whole object
// (UpdateSettingFields' mask only reaches UsgGeo's own top-level json tag,
// ip_filtering, not its four members), so a field the mask didn't name must
// survive by being carried forward from what the controller already held.
func usgGeoKitBackend(client *ui.ApiClient) resourcekit.Backend[settings.SettingUsgGeoIPFiltering] {
	return resourcekit.Backend[settings.SettingUsgGeoIPFiltering]{
		Read: func(ctx context.Context, site, _ string) (*settings.SettingUsgGeoIPFiltering, error) {
			_, geo, err := ui.GetSetting[*settings.UsgGeo](client, ctx, site)
			if err != nil {
				return nil, err
			}
			if geo.IPFiltering == nil {
				return &settings.SettingUsgGeoIPFiltering{}, nil
			}
			return geo.IPFiltering, nil
		},
		UpdateFields: func(
			ctx context.Context, site string, in *settings.SettingUsgGeoIPFiltering, fields ...string,
		) (*settings.SettingUsgGeoIPFiltering, error) {
			_, current, err := ui.GetSetting[*settings.UsgGeo](client, ctx, site)
			if err != nil {
				var notFound *ui.NotFoundError
				if !errors.As(err, &notFound) {
					return nil, err
				}
				current = &settings.UsgGeo{}
			}
			if current.IPFiltering == nil {
				current.IPFiltering = &settings.SettingUsgGeoIPFiltering{}
			}
			for _, field := range fields {
				switch field {
				case "action":
					current.IPFiltering.Action = in.Action
				case "countries":
					current.IPFiltering.Countries = in.Countries
				case "enabled":
					current.IPFiltering.Enabled = in.Enabled
				case "traffic_direction":
					current.IPFiltering.TrafficDirection = in.TrafficDirection
				}
			}
			if err := client.UpdateSetting(ctx, site, current); err != nil {
				return nil, err
			}
			return current.IPFiltering, nil
		},
	}
}

// usgGeoNotSupportedDiagnostic is the deleted writeUsgGeo's own
// controller-too-old diagnostic, copied verbatim.
func usgGeoNotSupportedDiagnostic(error) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.AddError(
		"Geo IP Filtering Not Supported By This Controller",
		"The `geo_ip_filtering_*` attributes are stored in the `usg_geo` setting, which "+
			"this controller does not expose. UniFi Network 10.x moved them out of the "+
			"`usg` setting. Remove them from the `usg` block, or upgrade the controller.",
	)
	return diags
}

// usgGeoKitDocument builds usg's Extra: written only when the plan sets at
// least one geo_ip_filtering_* attribute -- an empty mask is a no-op that
// SpecDocument's own Write skips before Backend.UpdateFields ever runs,
// which is exactly the predicate the deleted usgGeoConfigured checked by
// hand (any of the four non-null). Read unconditionally, the same as every
// other Extra. OnWriteNotFound reproduces writeUsgGeo's own diagnostic;
// OnReadNotFound is nil, since a read-time absence -- a controller that
// predates the split, or a site that never touched geo filtering -- is
// benign, the same tolerance readUSGSection gave a not-found usg_geo.
func usgGeoKitDocument(client *ui.ApiClient) resourcekit.Document[settingUsgModel] {
	spec := usgGeoKitSpec()
	spec.Backend = usgGeoKitBackend(client)
	return resourcekit.SpecDocument[settingUsgModel, settings.SettingUsgGeoIPFiltering]{
		Spec:            spec,
		OnWriteNotFound: usgGeoNotSupportedDiagnostic,
	}
}

// usgKitSection builds the usg entry for settingResource's Sections, bound to
// client via settingKitSections, which calls it with r.client.ApiClient.
func usgKitSection(client *ui.ApiClient) resourcekit.Section[settingResourceModel] {
	spec := usgKitSpec()
	spec.Backend = usgKitBackend(client)
	return resourcekit.SpecSection[settingResourceModel, settingUsgModel, settings.Usg]{
		SectionName:  "usg",
		Get:          func(m *settingResourceModel) *types.Object { return &m.USG },
		Set:          func(m *settingResourceModel, o types.Object) { m.USG = o },
		AttrTypes:    usgAttrTypes,
		Spec:         spec,
		AfterReceive: usgAfterReceive,
		Extra:        []resourcekit.Document[settingUsgModel]{usgGeoKitDocument(client)},
	}
}

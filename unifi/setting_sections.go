package unifi

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	ui "oddparts.dev/go-unifi/unifi"
	"oddparts.dev/go-unifi/unifi/settings"
	"oddparts.dev/terraform-provider-unifi/internal/resourcekit"
)

// settingSectionConfigured is the single place the "plan section non-null and
// known" rule lives; setting_syslog_validate.go's own ValidateConfig calls
// this instead of re-deriving it. Every resourcekit.SpecSection has its own
// equivalent check built in (Configured), so this one free function is what
// remains once every section is kit-served.
func settingSectionConfigured(o types.Object) bool {
	return !o.IsNull() && !o.IsUnknown()
}

// settingKitSectionTable names all of unifi_setting's sections, in their
// historical write order (the original thirteen, then each later addition
// in the order it landed), each a resourcekit.SpecSection kit constructor
// bound to the client settingKitSections is given. It replaces the
// splice-after-"ips" approach
// settingKitSections used while mgmt was the only section served from the
// kit -- that approach doesn't scale to several sections migrating in one
// task (the R2-B part 1 report flagged this: every further migration would
// need its own named splice point), where an ordered literal just names
// each row once. ips (Task 5c) was the last of the original thirteen still
// hand-written; the legacySection/settingSection/legacySectionAdapter
// machinery that adapted a hand-written section's Write/Read to
// resourcekit.Section existed only to serve rows this table no longer has,
// and was removed with it.
var settingKitSectionTable = []func(client *ui.ApiClient) resourcekit.Section[settingResourceModel]{
	autoSpeedtestKitSection,
	countryKitSection,
	dpiKitSection,
	lcmKitSection,
	networkOptimizationKitSection,
	ntpKitSection,
	syslogKitSection,
	dohKitSection,
	ipsKitSection,
	mgmtKitSection,
	radiusKitSection,
	usgKitSection,
	igmpSnoopingKitSection,
	localeKitSection,
	globalNatKitSection,
	sslInspectionKitSection,
	ipsecKitSection,
	dashboardKitSection,
	etherLightingKitSection,
	globalNetworkKitSection,
	trafficFlowKitSection,
	mdnsKitSection,
	teleportKitSection,
	magicSiteToSiteVpnKitSection,
	globalSwitchKitSection,
	netflowKitSection,
	radioAiKitSection,
	snmpKitSection,
	guestAccessKitSection,
	uswKitSection,
	globalApKitSection,
	connectivityKitSection,
	deviceSupervisionKitSection,
}

// settingKitSections adapts settingKitSectionTable to
// []resourcekit.Section[settingResourceModel], bound to r.client. Called
// from Configure, once r.client exists for every kit section's own backend
// to use.
func settingKitSections(r *settingResource) []resourcekit.Section[settingResourceModel] {
	sections := make([]resourcekit.Section[settingResourceModel], 0, len(settingKitSectionTable))
	for _, kit := range settingKitSectionTable {
		sections = append(sections, kit(r.client.ApiClient))
	}
	return sections
}

// settingBackend reads one section via ui.GetSetting.
func settingBackend[S any, PS interface {
	*S
	settings.Setting
}](client *ui.ApiClient) resourcekit.Backend[S] {
	return resourcekit.Backend[S]{
		Read: func(ctx context.Context, site, _ string) (*S, error) {
			_, doc, err := ui.GetSetting[PS](client, ctx, site)
			if err != nil {
				return nil, err
			}
			return doc, nil
		},
	}
}

// settingSection wires a section's Backend and Patch onto a SpecSection.
func settingSection[M, S, P any, PS interface {
	*S
	settings.Setting
}, PP interface {
	*P
	settings.Patch
}](
	name string,
	get func(*settingResourceModel) *types.Object,
	set func(*settingResourceModel, types.Object),
	attrTypes map[string]attr.Type,
	spec resourcekit.Spec[M, S],
	client *ui.ApiClient,
	explain ...func(error) error,
) resourcekit.SpecSection[settingResourceModel, M, S] {
	spec.Backend = settingBackend[S, PS](client)
	spec.Patch = settingPatcher[M, S, P, PS, PP](client, explain...)
	return resourcekit.SpecSection[settingResourceModel, M, S]{
		SectionName: name, Get: get, Set: set, AttrTypes: attrTypes, Spec: spec,
	}
}

// settingPatcher writes one section through the SDK's patch P. A section is
// addressed by site alone, and always exists, so there is no create. explain
// rewords a controller's refusal.
func settingPatcher[M, S, P any, PS interface {
	*S
	settings.Setting
}, PP interface {
	*P
	settings.Patch
}](client *ui.ApiClient, explain ...func(error) error) resourcekit.Patcher[M, S] {
	return resourcekit.PatchBackend[M, S, P]{
		Patch: func(ctx context.Context, site, _ string, p *P) (*S, error) {
			stored, err := patchSetting[S, PS](ctx, client, site, PP(p))
			if err != nil {
				for _, f := range explain {
					err = f(err)
				}
			}
			return stored, err
		},
	}
}

// auto_speedtest, country, dpi, lcm, network_optimization, ntp, syslog, doh,
// ips, mgmt, radius, usg and igmp_snooping all moved onto
// resourcekit.SpecSection -- see setting_auto_speedtest_descriptor_gen.go,
// setting_country_descriptor_gen.go, setting_dpi_descriptor_gen.go,
// setting_lcm_descriptor_gen.go,
// setting_network_optimization_descriptor_gen.go,
// setting_ntp_descriptor_gen.go, setting_syslog_descriptor_gen.go,
// setting_doh_descriptor.go, setting_ips_descriptor.go,
// setting_mgmt_descriptor.go, setting_radius_descriptor.go,
// setting_usg_descriptor.go and setting_igmp_snooping_descriptor_gen.go.
// ips_suppression (ips's own Extra) and usg_geo (usg's own Extra) moved the
// same way -- see setting_ips_descriptor.go's ipsSuppressionKitSpec/
// ipsSuppressionKitBackend and setting_usg_descriptor.go's usgGeoKitSpec/
// usgGeoKitBackend.
//
// locale, global_nat, ssl_inspection, ipsec, dashboard, ether_lighting,
// global_network, traffic_flow, mdns, teleport, magic_site_to_site_vpn,
// global_switch, netflow and radio_ai moved the same way too, each from
// the controller's own
// Locale/GlobalNat/SslInspection/Ipsec/Dashboard/EtherLighting/GlobalNetwork/TrafficFlow/Mdns/Teleport/MagicSiteToSiteVpn/GlobalSwitch/Netflow/RadioAi
// definition -- see setting_locale_descriptor_gen.go,
// setting_global_nat_descriptor_gen.go,
// setting_ssl_inspection_descriptor_gen.go,
// setting_ipsec_descriptor_gen.go, setting_dashboard_descriptor.go,
// setting_ether_lighting_descriptor.go,
// setting_global_network_descriptor_gen.go,
// setting_traffic_flow_descriptor_gen.go, setting_mdns_descriptor.go,
// setting_teleport_descriptor_gen.go,
// setting_magic_site_to_site_vpn_descriptor_gen.go,
// setting_global_switch_descriptor.go, setting_netflow_descriptor_gen.go and
// setting_radio_ai_descriptor.go. radio_ai is the one section whose
// AfterReceive is NOT a plain unconditional mirror -- see
// setting_radio_ai_descriptor.go's own comment.
//
// snmp moved the same way too, from the controller's own Snmp definition --
// see setting_snmp_descriptor.go. Its AfterReceive is radius-shaped, not a
// plain unconditional mirror either: community and password are
// Optional+Computed+Sensitive secrets the controller echoes back verbatim
// (pinned by this dispatch's own live-controller probe, Task 0), so
// snmpAfterReceive plan-conditions both the same way radiusAfterReceive
// plan-conditions radius.secret.
//
// guest_access is new, not migrated -- it never had a hand-written
// write/readGuestAccessSection. Task 2 of
// .superpowers/sdd/plan-r2b-guest-access lands its 21 core scalars only;
// see setting_guest_access_descriptor.go's own comment for what the
// remaining 71 of settings.GuestAccess's 92 fields wait on.
//
// usw, global_ap, connectivity and device_supervision are new too, not
// migrated -- each exposed straight from the controller's own
// Usw/GlobalAp/Connectivity/DeviceSupervision definition; see
// setting_usw_descriptor_gen.go, setting_global_ap_descriptor_gen.go,
// setting_connectivity_descriptor_gen.go and
// setting_device_supervision_descriptor_gen.go.

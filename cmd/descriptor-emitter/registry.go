package main

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	resource_acl_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_acl_rule"
	resource_ap_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ap_group"
	resource_bgp "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_bgp"
	resource_client "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_client"
	resource_client_qos_rate "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_client_qos_rate"
	resource_content_filtering "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_content_filtering"
	resource_device "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_device"
	resource_dhcp_option "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dhcp_option"
	resource_dns_record "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dns_record"
	resource_dpi_app "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dpi_app"
	resource_dpi_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dpi_group"
	resource_dynamic_dns "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dynamic_dns"
	resource_firewall_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_group"
	resource_firewall_policy "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_policy"
	resource_firewall_policy_order "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_policy_order"
	resource_firewall_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_rule"
	resource_firewall_zone "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_firewall_zone"
	resource_global_config_network "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_global_config_network"
	resource_hotspot_op "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_hotspot_op"
	resource_hotspot_package "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_hotspot_package"
	resource_nat "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_nat"
	resource_network "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_network"
	resource_ospf_router "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ospf_router"
	resource_port_forward "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_port_forward"
	resource_port_profile "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_port_profile"
	resource_power_supervisor "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_power_supervisor"
	resource_qos_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_qos_rule"
	resource_radius_profile "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_radius_profile"
	resource_radius_user "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_radius_user"
	resource_schedule_task "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_schedule_task"
	resource_setting "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_setting"
	resource_site "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_site"
	resource_site_to_site_vpn "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_site_to_site_vpn"
	resource_static_route "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_static_route"
	resource_traffic_route "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_traffic_route"
	resource_vpn_client "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_client"
	resource_vpn_server "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_vpn_server"
	resource_wan "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wan"
	resource_wan_sla "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wan_sla"
	resource_wireguard_peer "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wireguard_peer"
	resource_wlan "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wlan"
	resource_wlan_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_wlan_group"
)

// surface is one descriptor the emitter serves. Everything else about it is
// derived: the SDK struct from the mapping artifact, the wires from the
// mapping's managed fields, the model from the schema's attributes.
type surface struct {
	// name is the shared basename: <name>.mapping.json,
	// <name>_descriptor.go and <name>_descriptor_gen.go.
	name string
	// schema builds the surface's generated schema. Nil for a settings
	// section, whose schema is the named SingleNestedAttribute of
	// unifi_setting's.
	schema func(context.Context) schema.Schema
	// section names the resource_setting attribute a section descriptor
	// serves; empty for a managed resource.
	section string
	// handModel keeps the top-level model struct in the hand descriptor: the
	// resource injects an attribute the generated schema does not carry
	// (site_to_site_vpn's and wlan's write-only secrets), so a schema-derived
	// model would be missing a member the framework requires.
	handModel bool
	// handNested keeps the nested element models and attr-type maps hand,
	// for the same reason one nesting level down (vpn_client's wireguard
	// object gains private_key_wo at serve time).
	handNested bool
	// mirror emits the whole descriptor -- Spec, Backend, Section -- for a
	// settings section that reads the document, writes back the wires the
	// plan named, and does nothing else. A section with a hook, a sibling
	// document or a conditional write is not a mirror.
	//
	// crud is the managed-resource counterpart: the Spec, schema, list and
	// Backend of a resource whose whole life is the SDK's five site-scoped
	// methods over the generated field list, listed and filtered by name.
	//
	// singleton is the resource counterpart for an object the controller
	// holds one of per site, with no create, delete or list in the SDK.
	mirror    bool
	crud      bool
	singleton bool
	// patchType names the patch when it is not <struct>Patch: a network has one
	// for each purpose, and a device needs more than the SDK's.
	patchType string
	// replaces says the endpoint stores the whole object it is sent, so a
	// removed optional attribute is cleared by deleting its key.
	replaces bool
	// clearZero names the wires a controller was measured to clear when sent
	// "", 0 or [], for a merging endpoint, or requires on a replaced object.
	clearZero []string
	// subject names the surface in diagnostics ("NetFlow Setting"). The one
	// token no artifact spells: the schema carries the wire name, not the
	// capitalisation a practitioner reads in an error.
	subject string
}

func (s surface) built(ctx context.Context) schema.Schema {
	if s.section == "" {
		return s.schema(ctx)
	}
	built := resource_setting.SettingResourceSchema(ctx)
	nested := built.Attributes[s.section].(schema.SingleNestedAttribute) //nolint:forcetypeassert // every section is a SingleNestedAttribute in the generated schema; a mismatch is a generator regression to fail loudly on.
	return schema.Schema{Attributes: nested.Attributes}
}

var surfaces = []surface{
	{name: "ap_group", schema: resource_ap_group.ApGroupResourceSchema, replaces: true},
	{name: "client", schema: resource_client.ClientResourceSchema, handNested: true},
	{name: "device", schema: resource_device.DeviceResourceSchema, handNested: true, patchType: "devicePatch"},
	{name: "firewall_policy", schema: resource_firewall_policy.FirewallPolicyResourceSchema, handNested: true, replaces: true},
	{name: "firewall_policy_order", schema: resource_firewall_policy_order.FirewallPolicyOrderResourceSchema},
	// nat: source_filter and destination_filter are one shared shape over two
	// distinct SDK structs, kept hand as one natFilterModel like
	// firewall_policy's endpoint.
	{name: "nat", schema: resource_nat.NatResourceSchema, handNested: true, replaces: true},
	// ospf_router: areas and interfaces are plain list_nested objects with no
	// injected secret, so the emitter writes their element models and the hand
	// descriptor lays ObjectListField encode/decode over them.
	{name: "firewall_rule", schema: resource_firewall_rule.FirewallRuleResourceSchema, clearZero: []string{"dst_address", "dst_address_ipv6", "dst_firewallgroup_ids", "dst_networkconf_id", "dst_port", "icmp_typename", "icmpv6_typename", "ipsec", "protocol", "protocol_v6", "src_address", "src_address_ipv6", "src_firewallgroup_ids", "src_networkconf_id", "src_port"}},
	{name: "ospf_router", schema: resource_ospf_router.OspfRouterResourceSchema, replaces: true},
	{name: "network", schema: resource_network.NetworkResourceSchema, handNested: true, patchType: "ui.LANPatch"},
	{name: "port_forward", schema: resource_port_forward.PortForwardResourceSchema},
	{name: "port_profile", schema: resource_port_profile.PortProfileResourceSchema, clearZero: []string{
		"name", "port_security_mac_address", "priority_queue1_level", "priority_queue2_level",
		"priority_queue3_level", "priority_queue4_level", "voice_networkconf_id",
	}},
	{name: "power_supervisor", schema: resource_power_supervisor.PowerSupervisorResourceSchema, replaces: true},
	{name: "radius_profile", schema: resource_radius_profile.RadiusProfileResourceSchema},
	// site: the schema has no site attribute (a site is not site-scoped),
	// so the hand model carries an untagged dummy member for Spec.Site.
	{name: "site", schema: resource_site.SiteResourceSchema, handModel: true, patchType: "sitePatch"},
	{name: "site_to_site_vpn", schema: resource_site_to_site_vpn.SiteToSiteVpnResourceSchema, handModel: true, patchType: "ui.SiteVPNPatch"},
	{name: "static_route", schema: resource_static_route.StaticRouteResourceSchema},
	{name: "traffic_route", schema: resource_traffic_route.TrafficRouteResourceSchema, handNested: true, replaces: true},
	{name: "vpn_client", schema: resource_vpn_client.VpnClientResourceSchema, handNested: true, patchType: "ui.VPNClientPatch"},
	{name: "vpn_server", schema: resource_vpn_server.VpnServerResourceSchema, handNested: true, patchType: "ui.UserVPNPatch"},
	{name: "wan", schema: resource_wan.WanResourceSchema, handNested: true, patchType: "wanPatch", clearZero: []string{"wan_ip_aliases"}},
	{name: "wlan", schema: resource_wlan.WlanResourceSchema, handModel: true},
	{name: "bgp", schema: resource_bgp.BgpResourceSchema, replaces: true},
	{name: "client_qos_rate", schema: resource_client_qos_rate.ClientQosRateResourceSchema},
	// content_filtering: schedule is a plain single_nested object with no
	// injected secret, so the emitter writes its model and attr-type map and
	// the hand descriptor lays an ObjectField encode/decode over it, like
	// ospf_router's areas and interfaces one nesting level up.
	{name: "content_filtering", schema: resource_content_filtering.ContentFilteringResourceSchema, replaces: true},
	{name: "dhcp_option", schema: resource_dhcp_option.DhcpOptionResourceSchema, crud: true, subject: "DHCP Option"},
	{name: "dns_record", schema: resource_dns_record.DnsRecordResourceSchema, replaces: true},
	{name: "dpi_app", schema: resource_dpi_app.DpiAppResourceSchema, crud: true, subject: "DPI Application", clearZero: []string{"apps", "cats"}},
	{name: "dpi_group", schema: resource_dpi_group.DpiGroupResourceSchema, crud: true, subject: "DPI Group", clearZero: []string{"dpiapp_ids"}},
	{name: "dynamic_dns", schema: resource_dynamic_dns.DynamicDnsResourceSchema, clearZero: []string{"server"}},
	{name: "firewall_group", schema: resource_firewall_group.FirewallGroupResourceSchema},
	{name: "firewall_zone", schema: resource_firewall_zone.FirewallZoneResourceSchema, replaces: true},
	{
		name: "global_config_network", schema: resource_global_config_network.GlobalConfigNetworkResourceSchema,
		singleton: true, subject: "Global Network Configuration",
	},
	{name: "hotspot_op", schema: resource_hotspot_op.HotspotOpResourceSchema, crud: true, subject: "Hotspot Operator", clearZero: []string{"note"}},
	// hotspot_package: amount and trial_reset are float64 on the wire, a
	// shape no generated field kind covers, so the hand descriptor lays a
	// resourcekit.Float64Field over each with resourcekit.Override.
	{name: "hotspot_package", schema: resource_hotspot_package.HotspotPackageResourceSchema, clearZero: []string{"charged_as", "index", "limit_down", "limit_quota", "limit_up"}},
	{name: "qos_rule", schema: resource_qos_rule.QosRuleResourceSchema, replaces: true},
	{name: "wan_sla", schema: resource_wan_sla.WanSlaResourceSchema, replaces: true},
	{name: "acl_rule", schema: resource_acl_rule.AclRuleResourceSchema, replaces: true, clearZero: []string{"specific_enforcers"}},
	{name: "radius_user", schema: resource_radius_user.RadiusUserResourceSchema, clearZero: []string{"networkconf_id"}},
	{name: "schedule_task", schema: resource_schedule_task.ScheduleTaskResourceSchema},
	{name: "setting_auto_speedtest", section: "auto_speedtest", mirror: true, subject: "Auto Speedtest Setting"},
	{name: "setting_dashboard", section: "dashboard"},
	{name: "setting_doh", section: "doh"},
	{name: "setting_ether_lighting", section: "ether_lighting"},
	{name: "setting_global_switch", section: "global_switch"},
	{name: "setting_igmp_snooping", section: "igmp_snooping"},
	{name: "setting_ips", section: "ips"},
	{name: "setting_ipsec", section: "ipsec"},
	{name: "setting_mdns", section: "mdns"},
	{name: "setting_usg", section: "usg"},
	{name: "setting_connectivity", section: "connectivity", mirror: true, subject: "Connectivity Setting"},
	{name: "setting_country", section: "country", mirror: true, subject: "Country Setting"},
	{name: "setting_device_supervision", section: "device_supervision", mirror: true, subject: "Device Supervision Setting"},
	{name: "setting_dpi", section: "dpi", mirror: true, subject: "DPI Setting"},
	{name: "setting_global_ap", section: "global_ap", mirror: true, subject: "Global AP Setting"},
	{name: "setting_global_nat", section: "global_nat", mirror: true, subject: "Global NAT Setting"},
	{name: "setting_global_network", section: "global_network", mirror: true, subject: "Global Network Setting"},
	{name: "setting_guest_access", section: "guest_access"},
	{name: "setting_lcm", section: "lcm", mirror: true, subject: "LCM Setting"},
	{name: "setting_locale", section: "locale"},
	{name: "setting_magic_site_to_site_vpn", section: "magic_site_to_site_vpn", mirror: true, subject: "Magic Site-to-Site VPN Setting"},
	{name: "setting_mgmt", section: "mgmt"},
	{name: "setting_netflow", section: "netflow", mirror: true, subject: "NetFlow Setting"},
	{name: "setting_network_optimization", section: "network_optimization", mirror: true, subject: "Network Optimization Setting"},
	{name: "setting_ntp", section: "ntp", mirror: true, subject: "NTP Setting"},
	{name: "setting_radio_ai", section: "radio_ai"},
	{name: "setting_radius", section: "radius"},
	{name: "setting_snmp", section: "snmp"},
	{name: "setting_ssl_inspection", section: "ssl_inspection", mirror: true, subject: "SSL Inspection Setting"},
	{name: "setting_syslog", section: "syslog", mirror: true, subject: "Syslog Setting"},
	{name: "setting_teleport", section: "teleport", mirror: true, subject: "Teleport Setting"},
	{name: "setting_traffic_flow", section: "traffic_flow", mirror: true, subject: "Traffic Flow Setting"},
	{name: "setting_usw", section: "usw", mirror: true, subject: "USW Setting"},
	{name: "wireguard_peer", schema: resource_wireguard_peer.WireguardPeerResourceSchema, replaces: true},
	{name: "wlan_group", schema: resource_wlan_group.WlanGroupResourceSchema, crud: true, subject: "WLAN Group"},
}

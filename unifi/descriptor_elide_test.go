package unifi

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"

	resource_acl_rule "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_acl_rule"
	resource_ap_group "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_ap_group"
	resource_bgp "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_bgp"
	resource_client "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_client"
	resource_client_qos_rate "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_client_qos_rate"
	resource_content_filtering "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_content_filtering"
	resource_device "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_device"
	resource_dhcp_option "github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dhcp_option"
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/generated/resource_dns_record"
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
	"github.com/ubiquiti-community/terraform-provider-unifi/internal/resourcekit"
	ui "oddparts.dev/go-unifi/unifi"
)

// Every descriptor must agree with the two things it was transcribed from: the
// generated schema, for what a zero from the API means, and the SDK struct, for
// what each field is called on the wire.
//
// This exists because the value was unverified: flipping all seven of
// dns_record's left the whole package green, so a descriptor generated across
// every surface could carry the wrong value everywhere and nothing would say
// so. resourcekit's own tests prove the check goes red on that mutation
// against a probe; the cases here apply it to the descriptors we ship.
func TestEveryDescriptorAgreesWithItsSchemaAndItsSDK(t *testing.T) {
	ctx := context.Background()

	checks := map[string]func(*testing.T){
		"dynamic_dns": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(dynamicDNSKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				dynamicDNSKitSpec(), resource_dynamic_dns.DynamicDnsResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"power_supervisor": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(powerSupervisorKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				powerSupervisorKitSpec(), resource_power_supervisor.PowerSupervisorResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"site": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(siteKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				siteKitSpec(), resource_site.SiteResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"bgp": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(bgpKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				bgpKitSpec(), resource_bgp.BgpResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"dhcp_option": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(dhcpOptionKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				dhcpOptionKitSpec(), resource_dhcp_option.DhcpOptionResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"global_config_network": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(globalConfigNetworkKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				globalConfigNetworkKitSpec(), resource_global_config_network.GlobalConfigNetworkResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"schedule_task": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(scheduleTaskKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				scheduleTaskKitSpec(), resource_schedule_task.ScheduleTaskResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"dpi_app": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(dpiAppKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				dpiAppKitSpec(), resource_dpi_app.DpiAppResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"dpi_group": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(dpiGroupKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				dpiGroupKitSpec(), resource_dpi_group.DpiGroupResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"hotspot_op": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(hotspotOpKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				hotspotOpKitSpec(), resource_hotspot_op.HotspotOpResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		// hotspot_package carries amount and trial_reset by hand, both plain
		// Float64Field entries with no nested members, so no NestedProblems
		// check is needed alongside WireNameProblems/ElideProblems.
		"hotspot_package": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(hotspotPackageKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				hotspotPackageKitSpec(), resource_hotspot_package.HotspotPackageResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"wlan_group": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(wlanGroupKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				wlanGroupKitSpec(), resource_wlan_group.WlanGroupResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"firewall_zone": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(firewallZoneKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				firewallZoneKitSpec(), resource_firewall_zone.FirewallZoneResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"traffic_route": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(trafficRouteKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				trafficRouteKitSpec(), resource_traffic_route.TrafficRouteResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"vpn_server": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(vpnServerKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				vpnServerKitSpec(), resource_vpn_server.VpnServerResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"firewall_group": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(firewallGroupKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				firewallGroupKitSpec(), resource_firewall_group.FirewallGroupResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"client_qos_rate": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(clientQosRateKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				clientQosRateKitSpec(), resource_client_qos_rate.ClientQosRateResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"firewall_rule": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(firewallRuleKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				firewallRuleKitSpec(), resource_firewall_rule.FirewallRuleResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"port_profile": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(portProfileKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				portProfileKitSpec(), resource_port_profile.PortProfileResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"radius_user": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(radiusUserKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				radiusUserKitSpec(), resource_radius_user.RadiusUserResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"site_to_site_vpn": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(siteToSiteVPNKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				siteToSiteVPNKitSpec(), resource_site_to_site_vpn.SiteToSiteVpnResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"wlan": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(wlanKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				wlanKitSpec(), resource_wlan.WlanResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"port_forward": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(portForwardKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				portForwardKitSpec(), resource_port_forward.PortForwardResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"vpn_client": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(vpnClientKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				vpnClientKitSpec(), resource_vpn_client.VpnClientResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"static_route": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(staticRouteKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				staticRouteKitSpec(), resource_static_route.StaticRouteResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"firewall_policy": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(firewallPolicyKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(firewallPolicyKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				firewallPolicyKitSpec(),
				resource_firewall_policy.FirewallPolicyResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"firewall_policy_order": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(firewallPolicyOrderKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.ElideProblems(
				firewallPolicyOrderKitSpec(), resource_firewall_policy_order.FirewallPolicyOrderResourceSchema(ctx)) {
				t.Error(problem)
			}
		},
		// nat carries source_filter and destination_filter, whose invert_address
		// and invert_port members the SDK emits without omitempty: NestedProblems
		// is what checks they are declared rather than sent as a silent zero.
		"nat": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(natKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(natKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				natKitSpec(), resource_nat.NatResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		// ospf_router carries areas and interfaces, whose passive_interface member
		// the SDK emits without omitempty: NestedProblems checks it is declared
		// rather than sent as a silent zero.
		"ospf_router": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(ospfRouterKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(ospfRouterKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				ospfRouterKitSpec(), resource_ospf_router.OspfRouterResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		// content_filtering carries schedule, a single_nested object whose
		// only member (mode) the SDK emits with omitempty, so there is no
		// force-emitted member for NestedProblems to catch.
		"content_filtering": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(contentFilteringKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				contentFilteringKitSpec(), resource_content_filtering.ContentFilteringResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"qos_rule": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(qosRuleKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				qosRuleKitSpec(), resource_qos_rule.QosRuleResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"acl_rule": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(aclRuleKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				aclRuleKitSpec(), resource_acl_rule.AclRuleResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"wan_sla": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(wanSlaKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				wanSlaKitSpec(), resource_wan_sla.WanSlaResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"radius_profile": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(radiusProfileKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(radiusProfileKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				radiusProfileKitSpec(), resource_radius_profile.RadiusProfileResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"ap_group": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(apGroupKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				apGroupKitSpec(), resource_ap_group.ApGroupResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"device": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(deviceKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(deviceKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				deviceKitSpec(), resource_device.DeviceResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"wan": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(wanKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(wanKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				wanKitSpec(), resource_wan.WanResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"network": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(networkKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(networkKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				networkKitSpec(), resource_network.NetworkResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"client": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(clientKitSpec()) {
				t.Error(problem)
			}
			for _, problem := range resourcekit.NestedProblems(clientKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				clientKitSpec(), resource_client.ClientResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"wireguard_peer": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(wireguardPeerKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				wireguardPeerKitSpec(),
				resource_wireguard_peer.WireguardPeerResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
		"dns_record": func(t *testing.T) {
			for _, problem := range resourcekit.WireNameProblems(dnsRecordKitSpec()) {
				t.Error(problem)
			}
			problems := resourcekit.ElideProblems(
				dnsRecordKitSpec(), resource_dns_record.DnsRecordResourceSchema(ctx))
			for _, problem := range problems {
				t.Error(problem)
			}
		},
	}

	// The table must cover every kit surface: refusing an empty table isn't
	// enough, since a table missing one entry still passes (the named
	// surfaces check out, the count is non-zero, and the missing one reads
	// exactly like a surface with no problems) -- the same blind spot this
	// check exists to remove, one level up. So the set is compared against
	// the surfaces the provider actually serves from the kit, derived by
	// the same AST walk the policy check uses rather than a second
	// hand-kept list.
	// kitServedSurfaces is keyed by Terraform type name, which is what the
	// table's own keys are once the provider prefix comes off.
	want := map[string]bool{}
	for typeName := range kitServedSurfaces(t) {
		want[strings.TrimPrefix(typeName, "unifi_")] = true
	}

	var missing, extra []string
	for name := range want {
		if _, ok := checks[name]; !ok {
			missing = append(missing, name)
		}
	}
	for name := range checks {
		if !want[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("%v are served from the kit and no case checks their Elide values; "+
			"the descriptor ships unverified in exactly the dimension this test exists for", missing)
	}
	if len(extra) > 0 {
		t.Errorf("%v are checked here but no longer served from the kit; "+
			"a case for a surface that is gone reads as coverage and is none", extra)
	}
	if len(checks) == 0 {
		t.Fatal("no descriptors are being checked; this test cannot fail and is worthless")
	}
	for name, check := range checks {
		t.Run(name, check)
	}
}

// TestTheShippedDescriptorMutatesToExactlyItsFieldCount is the end-to-end
// control, and it asserts an exact number rather than "at least one": a
// wrong Elide value already in the shipped descriptor would be "corrected"
// by the flip, cancelling one of the control's own detections and yielding
// a plausible-looking but wrong count. Asserting the exact field count is
// what makes that impossible to hide: if a future edit leaves one field
// correct under mutation, this fails rather than quietly reporting one
// fewer.
func TestTheShippedDescriptorMutatesToExactlyItsFieldCount(t *testing.T) {
	ctx := context.Background()
	spec := dnsRecordKitSpec()

	flipped := spec
	flipped.Fields = nil
	elidable := 0
	for _, field := range spec.Fields {
		if wrapper, ok := field.(interface {
			Inner() resourcekit.Field[dnsRecordKitModel, ui.DNSRecord]
		}); ok {
			field = wrapper.Inner()
		}
		value := reflect.ValueOf(field)
		if !value.FieldByName("Elide").IsValid() {
			flipped.Fields = append(flipped.Fields, field) // BoolField: nothing to flip
			continue
		}
		elidable++
		mutated := reflect.New(value.Type()).Elem()
		mutated.Set(value)
		elide := mutated.FieldByName("Elide")
		elide.SetBool(!elide.Bool())
		// Checked, because a forced assertion here would report "interface
		// conversion" and leave the reader to work out which field kind
		// stopped satisfying Field -- which is the thing this control would
		// be telling them about.
		field, ok := mutated.Interface().(resourcekit.Field[dnsRecordKitModel, ui.DNSRecord])
		if !ok {
			t.Fatalf("a mutated %T no longer satisfies Field, so the flipped descriptor "+
				"cannot be built", mutated.Interface())
		}
		flipped.Fields = append(flipped.Fields, field)
	}

	if elidable == 0 {
		t.Fatal("no field carries an Elide, so this control cannot fail")
	}
	problems := resourcekit.ElideProblems(flipped, resource_dns_record.DnsRecordResourceSchema(ctx))
	if len(problems) != elidable {
		t.Fatalf("flipping every Elide produced %d problem(s) for %d elidable field(s); "+
			"a shortfall means a value was already wrong and the mutation corrected it: %v",
			len(problems), elidable, problems)
	}
}

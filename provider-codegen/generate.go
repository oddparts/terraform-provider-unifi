package providercodegen

// sdkbootstrap resolves go-unifi the way the build does -- through go.mod and
// its replace -- so a bump is one go.mod edit and nothing here can go stale.
//go:generate -command sdkbootstrap go run ../cmd/sdk-bootstrap -package oddparts.dev/go-unifi/unifi
// The SDK also ships measured controller behaviour, one artifact per release
// it serves; this carries the pinned module's copies in-repo, source-stamped,
// so downstream consumers read committed bytes and drift shows up as a diff.
//go:generate sdkbootstrap -behavior-output bootstrap/behavior.json
//go:generate sdkbootstrap -struct FirewallPolicy -resource unifi_firewall_policy -output bootstrap/go-unifi-v1.103.0-firewall-policy.json
//go:generate sdkbootstrap -struct FirewallZone -resource unifi_firewall_zone -output bootstrap/go-unifi-v1.103.0-firewall-zone.json
//go:generate sdkbootstrap -struct PowerSupervisor -resource unifi_power_supervisor -output bootstrap/go-unifi-v1.103.0-power-supervisor.json
//go:generate sdkbootstrap -struct WLAN -resource unifi_wlan -output bootstrap/go-unifi-v1.103.0-wlan.json
//go:generate sdkbootstrap -struct DNSRecord -resource unifi_dns_record -output bootstrap/go-unifi-v1.103.0-dns-record.json
//go:generate sdkbootstrap -struct Site -resource unifi_site -output bootstrap/go-unifi-v1.103.0-site.json
//go:generate sdkbootstrap -struct APGroup -resource unifi_ap_group -output bootstrap/go-unifi-v1.103.0-ap-group.json
//go:generate sdkbootstrap -struct FirewallGroup -resource unifi_firewall_group -output bootstrap/go-unifi-v1.103.0-firewall-group.json
//go:generate sdkbootstrap -struct ClientGroup -resource unifi_client_qos_rate -output bootstrap/go-unifi-v1.103.0-client-qos-rate.json
//go:generate sdkbootstrap -struct WireGuardPeer -resource unifi_wireguard_peer -output bootstrap/go-unifi-v1.103.0-wireguard-peer.json
//go:generate sdkbootstrap -struct DynamicDNS -resource unifi_dynamic_dns -output bootstrap/go-unifi-v1.103.0-dynamic-dns.json
//go:generate sdkbootstrap -struct Account -resource unifi_radius_user -output bootstrap/go-unifi-v1.103.0-radius-user.json
//go:generate sdkbootstrap -struct BGPConfig -resource unifi_bgp -output bootstrap/go-unifi-v1.103.0-bgp.json
//go:generate sdkbootstrap -struct GlobalConfigNetwork -resource unifi_global_config_network -output bootstrap/go-unifi-v1.103.0-global-config-network.json
//go:generate sdkbootstrap -struct Routing -resource unifi_static_route -output bootstrap/go-unifi-v1.103.0-static-route.json
//go:generate sdkbootstrap -struct RADIUSProfile -resource unifi_radius_profile -output bootstrap/go-unifi-v1.103.0-radius-profile.json
//go:generate sdkbootstrap -struct FirewallRule -resource unifi_firewall_rule -output bootstrap/go-unifi-v1.103.0-firewall-rule.json
//go:generate sdkbootstrap -struct PortProfile -resource unifi_port_profile -output bootstrap/go-unifi-v1.103.0-port-profile.json
//go:generate sdkbootstrap -struct Network -resource unifi_site_to_site_vpn -output bootstrap/go-unifi-v1.103.0-site-to-site-vpn.json
//go:generate sdkbootstrap -struct Network -resource unifi_wan -output bootstrap/go-unifi-v1.103.0-wan.json
//go:generate sdkbootstrap -struct APGroup -resource unifi_ap_group -output bootstrap/go-unifi-v1.103.0-ap-group-ds.json
//go:generate sdkbootstrap -struct Client -struct ClientGroup -resource unifi_client -output bootstrap/go-unifi-v1.103.0-client.json
//go:generate sdkbootstrap -struct Client -struct ClientGroup -resource unifi_client -output bootstrap/go-unifi-v1.103.0-client-ds.json
//go:generate sdkbootstrap -struct Device -resource unifi_device -output bootstrap/go-unifi-v1.103.0-device.json
//go:generate sdkbootstrap -struct Network -resource unifi_network -output bootstrap/go-unifi-v1.103.0-network.json
//go:generate sdkbootstrap -struct Network -resource unifi_network -output bootstrap/go-unifi-v1.103.0-network-ds.json
//go:generate sdkbootstrap -struct PortForward -resource unifi_port_forward -output bootstrap/go-unifi-v1.103.0-port-forward.json
//go:generate sdkbootstrap -struct TrafficRoute -resource unifi_traffic_route -output bootstrap/go-unifi-v1.103.0-traffic-route.json
//go:generate sdkbootstrap -struct Network -resource unifi_vpn_client -output bootstrap/go-unifi-v1.103.0-vpn-client.json
//go:generate sdkbootstrap -struct Network -resource unifi_vpn_server -output bootstrap/go-unifi-v1.103.0-vpn-server.json
//go:generate sdkbootstrap -package oddparts.dev/go-unifi/unifi/settings -struct Usg -struct Rsyslogd -struct Ips -struct Lcm -struct Radius -struct Doh -struct Dpi -struct Mgmt -struct Ntp -struct Country -struct AutoSpeedtest -struct IgmpSnooping -struct NetworkOptimization -struct IpsSuppression -struct SettingUsgGeoIPFiltering -struct Locale -struct GlobalNat -struct SslInspection -struct Ipsec -struct Dashboard -struct EtherLighting -struct GlobalNetwork -struct TrafficFlow -struct Mdns -struct Teleport -struct MagicSiteToSiteVpn -struct GlobalSwitch -struct Netflow -struct RadioAi -struct Snmp -struct GuestAccess -struct Usw -struct GlobalAp -struct Connectivity -struct DeviceSupervision -resource unifi_setting -output bootstrap/go-unifi-v1.103.0-setting.json
//go:generate sdkbootstrap -struct Device -resource unifi_port -output bootstrap/go-unifi-v1.103.0-port-action.json
//go:generate sdkbootstrap -struct Device -resource unifi_device_restart -output bootstrap/go-unifi-v1.103.0-device-restart-action.json
//go:generate sdkbootstrap -struct Device -resource unifi_device_locate -output bootstrap/go-unifi-v1.103.0-device-locate-action.json
//go:generate sdkbootstrap -struct Device -resource unifi_device_upgrade -output bootstrap/go-unifi-v1.103.0-device-upgrade-action.json
//go:generate sdkbootstrap -struct Device -resource unifi_port_power_cycle -output bootstrap/go-unifi-v1.103.0-port-power-cycle-action.json
//go:generate sdkbootstrap -struct FirewallZone -resource unifi_firewall_zone -output bootstrap/go-unifi-v1.103.0-firewall-zone-ds.json
//go:generate sdkbootstrap -struct Account -resource unifi_radius_user -output bootstrap/go-unifi-v1.103.0-radius-user-ds.json
//go:generate sdkbootstrap -struct ClientGroup -resource unifi_client_qos_rate -output bootstrap/go-unifi-v1.103.0-client-qos-rate-ds.json
//go:generate sdkbootstrap -struct DNSRecord -resource unifi_dns_record -output bootstrap/go-unifi-v1.103.0-dns-record-ds.json
//go:generate sdkbootstrap -struct PortProfile -resource unifi_port_profile -output bootstrap/go-unifi-v1.103.0-port-profile-ds.json
//go:generate sdkbootstrap -struct RADIUSProfile -resource unifi_radius_profile -output bootstrap/go-unifi-v1.103.0-radius-profile-ds.json
//go:generate sdkbootstrap -struct Device -resource unifi_device -output bootstrap/go-unifi-v1.103.0-device-ds.json
//go:generate sdkbootstrap -struct WLAN -resource unifi_wlan -output bootstrap/go-unifi-v1.103.0-wlan-ds.json
//go:generate sdkbootstrap -struct FirewallGroup -resource unifi_firewall_group -output bootstrap/go-unifi-v1.103.0-firewall-group-ds.json
//go:generate sdkbootstrap -struct Network -resource unifi_wan -output bootstrap/go-unifi-v1.103.0-wan-ds.json
//go:generate sdkbootstrap -struct Network -resource unifi_vpn_server -output bootstrap/go-unifi-v1.103.0-vpn-server-ds.json
//go:generate sdkbootstrap -struct ClientInfo -resource unifi_client_info -output bootstrap/go-unifi-v1.103.0-client-info-ds.json
//go:generate sdkbootstrap -struct ClientInfo -resource unifi_client_info_list -output bootstrap/go-unifi-v1.103.0-client-info-list-ds.json
//go:generate sdkbootstrap -struct Client -struct ClientInfo -resource unifi_client_list -output bootstrap/go-unifi-v1.103.0-client-list-ds.json

//go:generate sdkbootstrap -struct WLANGroup -resource unifi_wlan_group -output bootstrap/go-unifi-v1.103.0-wlan-group.json

//go:generate sdkbootstrap -struct DHCPOption -resource unifi_dhcp_option -output bootstrap/go-unifi-v1.103.0-dhcp-option.json

//go:generate sdkbootstrap -struct ScheduleTask -resource unifi_schedule_task -output bootstrap/go-unifi-v1.103.0-schedule-task.json
//go:generate sdkbootstrap -struct DpiApp -resource unifi_dpi_app -output bootstrap/go-unifi-v1.103.0-dpi-app.json

//go:generate sdkbootstrap -struct DpiGroup -resource unifi_dpi_group -output bootstrap/go-unifi-v1.103.0-dpi-group.json

//go:generate sdkbootstrap -struct HotspotOp -resource unifi_hotspot_op -output bootstrap/go-unifi-v1.103.0-hotspot-op.json

//go:generate sdkbootstrap -struct Nat -resource unifi_nat -output bootstrap/go-unifi-v1.103.0-nat.json

//go:generate sdkbootstrap -struct OSPFRouter -resource unifi_ospf_router -output bootstrap/go-unifi-v1.103.0-ospf-router.json

//go:generate sdkbootstrap -struct ContentFiltering -resource unifi_content_filtering -output bootstrap/go-unifi-v1.103.0-content-filtering.json
//go:generate sdkbootstrap -struct HotspotPackage -resource unifi_hotspot_package -output bootstrap/go-unifi-v1.103.0-hotspot-package.json
//go:generate sdkbootstrap -struct FirewallPolicyOrder -resource unifi_firewall_policy_order -output bootstrap/go-unifi-v1.103.0-firewall-policy-order.json
//go:generate sdkbootstrap -struct QOSRule -resource unifi_qos_rule -output bootstrap/go-unifi-v1.103.0-qos-rule.json
//go:generate sdkbootstrap -struct WANSLA -resource unifi_wan_sla -output bootstrap/go-unifi-v1.103.0-wan-sla.json
//go:generate sdkbootstrap -struct ACLRule -resource unifi_acl_rule -output bootstrap/go-unifi-v1.103.0-acl-rule.json

// Compiles every policy and writes its mapping report and schema package.
// New sdkbootstrap lines must go above this.
//go:generate go run ../cmd/provider-spec-compiler -behavior bootstrap/behavior.json -policy-dir policy -bootstrap-prefix bootstrap/go-unifi-v1.103.0- -grouping-mappings-for setting -output-dir generated -schema-dir ../internal/generated -surface-file ../surface/resources_gen.go

// The descriptor emitter writes unifi/*_descriptor_gen.go from the mapping
// artifacts above, the generated schemas and the SDK structs: the mechanical
// half of each kit descriptor, and the whole of one whose every token the
// artifacts determine. A hand descriptor exists only where a surface carries
// judgment, and lays it over the generated list with resourcekit.Override.
//go:generate go run ../cmd/descriptor-emitter -mappings generated -descriptors ../unifi

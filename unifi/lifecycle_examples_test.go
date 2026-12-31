package unifi

// lifecycleUncovered names the resources and settings sections the lifecycle
// test leaves out, with the reason.
var lifecycleUncovered = map[string]string{}

func lifecycleObjects() map[string]lifecycleObject {
	objects := map[string]lifecycleObject{
		"unifi_acl_rule": {
			collections: func() []*wireCollection { return []*wireCollection{aclRuleCollection()} },
			shapes: []map[string]any{
				aclRuleBase(), merged(aclRuleMAC(), map[string]any{"destination": map[string]any{
					"type": "CLIENT_MAC", "client_macs": []any{"00:00:5e:00:53:04"}, "mac_mask": "ff:ff:ff:00:00:00",
				}}),
				merged(aclRuleFull(), map[string]any{
					"source":      map[string]any{"type": "IP_OR_SUBNET", "ips": []any{"192.0.2.0/24"}},
					"destination": map[string]any{"type": "NETWORK", "network_ids": []any{"net1", "net2"}},
				}), aclRuleFull(),
			},
			change: map[string]map[string]any{
				"type": {
					"type": "IPV6", "source.ports": nil, "destination.ports": nil, "destination.ips": []any{"2001:db8::/64"},
				},
				"source.type":      {"source.type": "IP_OR_SUBNET", "source.network_ids": nil, "source.ips": []any{"198.51.100.0/24"}},
				"destination.type": {"destination.type": "NETWORK", "destination.ips": nil, "destination.network_ids": []any{"net3"}},
			},
		},
		"unifi_ap_group": {
			collections: func() []*wireCollection { return []*wireCollection{apGroupWireCollection()} },
			shapes:      []map[string]any{apGroupWireConfig("lab", "00:00:5e:00:53:01", "00:00:5e:00:53:02")},
		},
		"unifi_bgp": {
			collections: func() []*wireCollection { return []*wireCollection{bgpWireCollection()} },
			shapes: []map[string]any{
				merged(bgpWireStructured(bgpWirePeer("edge", map[string]any{
					"description": "uplink", "networks": []any{"10.0.0.0/24"},
				})), map[string]any{"enabled": true, "description": "lab", "upload_file_name": "bgp.conf"}),
				{"config": "router bgp 64600"},
			},
			wires:    map[string]string{"asn": "frr_bgpd_config", "router_id": "frr_bgpd_config", "peers": "frr_bgpd_config"},
			reimport: map[string]string{"asn": generatedConfig, "router_id": generatedConfig, "peers": generatedConfig},
		},
		"unifi_client": {
			recreates:   "mac",
			collections: func() []*wireCollection { return clientSiteCollections("default") },
			shapes: []map[string]any{clientWith(nil), clientFull(map[string]any{
				"groups": []any{"cameras", "printers"}, "qos_rate": map[string]any{"name": "slow", "max_up": 600, "max_down": 1200},
				"allow_existing": true, "skip_forget_on_destroy": false,
			}), clientWith(map[string]any{"qos_rate": map[string]any{"id": "fffffffffffffffffffffff1"}})},
			wires: map[string]string{
				"groups": "network-members-groups", "qos_rate.id": "usergroup_id",
				"qos_rate.name": "usergroup usergroup_id", "qos_rate.max_up": "usergroup", "qos_rate.max_down": "usergroup",
			},
			deletes: "forget-sta",
		},
		"unifi_client_qos_rate": simple("usergroup", clientQosRateBase(), clientQosRateFull()),
		"unifi_content_filtering": {
			collections: func() []*wireCollection { return []*wireCollection{contentFilteringCollection()} },
			shapes:      []map[string]any{contentFilteringBase(), contentFilteringFull()},
		},
		"unifi_device": {
			collections: func() []*wireCollection {
				return append(deviceAP(), &wireCollection{path: "/api/s/default/rest/networkconf", v1: true, docs: []map[string]any{
					{"_id": deviceNetwork, "name": "office", "purpose": "corporate", "vlan": 10},
					{"_id": deviceVoice, "name": "voice", "purpose": "corporate", "vlan": 20},
				}})
			},
			shapes: []map[string]any{
				deviceWith(nil), deviceFull(),
				deviceDeclaring(devicePortFull(4, nil)),
				deviceDeclaring(map[string]any{
					"index": 4, "op_mode": "aggregate", "aggregate_members": []any{4, 5},
				}),
				deviceDeclaring(map[string]any{"index": 4, "op_mode": "mirror", "mirror_port_idx": 7}),
				deviceDeclaring(map[string]any{
					"index": 4, "stormctrl_type": "rate", "stormctrl_bcast_rate": 100, "stormctrl_mcast_rate": 200, "stormctrl_ucast_rate": 300,
				}),
				deviceRadios(deviceRadioFull(nil)),
				deviceDeclaring(map[string]any{"index": 4, "tagged_networkconf_ids": []any{deviceVoice}}),
			},
			remains: "a device is forgotten through the site manager",
			change: map[string]map[string]any{
				"config_network.netmask":               {"config_network.netmask": "255.255.0.0"},
				"port_override.tagged_networkconf_ids": {"port_override.tagged_networkconf_ids": []any{deviceNetwork}},
			},
			skip: map[string]string{"mac": "the fake controller has one device"},
			wires: map[string]string{
				"port_override": "port_overrides.port_idx", "port_override.index": "port_overrides port_overrides.port_idx",
				"radio_table.name": "radio_table", "outlet_overrides.index": "outlet_overrides",
				"port_override.tagged_networkconf_ids": "port_overrides.excluded_networkconf_ids",
			},
			identity: "port_overrides.port_idx",
			reimport: map[string]string{
				"port_override": "an import declares no port", "radio_table.dfs": "the controller discards it",
				"forget_on_destroy": "an import leaves it unset, so a destroy before the next apply keeps the device",
			},
			inert: map[string]string{"radio_table.dfs": "the controller discards it"},
			whole: "config_network",
		},
		"unifi_dhcp_option": simple("dhcpoption", dhcpOptionBase(), dhcpOptionFull()).keeps("width"),
		"unifi_dns_record": {
			recreates:   "name",
			collections: func() []*wireCollection { return []*wireCollection{dnsRecordCollection()} },
			shapes: []map[string]any{
				{"name": "host.example", "record_type": "A", "value": "10.0.0.1"},
				{
					"name": "host.example", "record_type": "A", "value": "10.0.0.1", "enabled": false,
					"port": 443, "priority": 10, "ttl": "5m0s", "weight": 5,
				},
			},
		},
		"unifi_dpi_app":        simple("dpiapp", dpiAppBase(), dpiAppFull()).keeps("qos_rate_max_down", "qos_rate_max_up"),
		"unifi_dpi_group":      simple("dpigroup", dpiGroupBase(), dpiGroupFull()),
		"unifi_dynamic_dns":    simple(dynamicDNSCollection, dynamicDNSBase(), dynamicDNSFull()).keeps("login", "password").replacedBy("interface service"),
		"unifi_firewall_group": simple("firewallgroup", firewallGroupBase()),
		"unifi_firewall_policy": {
			collections: func() []*wireCollection { return []*wireCollection{firewallPolicyCollection()} },
			shapes:      []map[string]any{firewallPolicyBase(), firewallPolicyFull()},
		},
		"unifi_firewall_policy_order": {
			recreates: "source_zone_id destination_zone_id",
			collections: func() []*wireCollection {
				return []*wireCollection{orderedPolicies([]string{"p1", "p2"}, []string{"p3", "p4"})}
			},
			shapes: []map[string]any{policyOrder([]any{"p2", "p1"}, []any{"p4", "p3"})},
			handle: "zone1:zone2", remains: "an order is only forgotten",
			change: map[string]map[string]any{
				"source_zone_id":        {"source_zone_id": "zone3", "before_predefined_ids": []any{}, "after_predefined_ids": []any{}},
				"destination_zone_id":   {"destination_zone_id": "zone3", "before_predefined_ids": []any{}, "after_predefined_ids": []any{"elsewhere"}},
				"before_predefined_ids": {"before_predefined_ids": []any{"p1", "p2"}},
				"after_predefined_ids":  {"after_predefined_ids": []any{"p3", "p4"}},
			},
			wires: map[string]string{
				"before_predefined_ids": "index firewall-policies.index", "after_predefined_ids": "index firewall-policies.index",
			},
			inert: map[string]string{"source_zone_id": "zone3 has no policies to order"},
		},
		"unifi_firewall_rule": simple("firewallrule", firewallRuleBase(), firewallRuleFull()).with(func(o *lifecycleObject) {
			o.change = map[string]map[string]any{
				"icmp_typename": {"icmp_typename": "any"}, "icmp_v6_typename": {"icmp_v6_typename": "bad-header"},
			}
		}),
		"unifi_firewall_zone": {
			collections: func() []*wireCollection { return []*wireCollection{firewallZoneCollection()} },
			shapes:      []map[string]any{firewallZoneBase(), {"name": "lab", "network_ids": []any{"net1", "net2"}}},
		},
		"unifi_global_config_network": {
			collections: func() []*wireCollection {
				return []*wireCollection{{
					path: "/v2/api/site/default/global/config/network", bare: true,
					docs: []map[string]any{{"mdns_enabled_for": "NONE", "default_security_posture": "ALLOW_ALL"}},
				}}
			},
			shapes: []map[string]any{{}},
			handle: "default", remains: "a site always has its configuration",
		},
		"unifi_hotspot_op":      simple("hotspotop", hotspotOpBase(), merged(hotspotOpBase(), map[string]any{"note": "lobby desk"})),
		"unifi_hotspot_package": simple("hotspotpackage", hotspotPackageBase(), hotspotPackageFull()).keeps("amount", "currency", "hours"),
		"unifi_nat": {
			collections: func() []*wireCollection { return []*wireCollection{natCollection()} },
			shapes:      []map[string]any{natBase(), natFull()},
			wires:       map[string]string{"type": "ip_address"},
		},
		"unifi_network": {
			collections: func() []*wireCollection { return []*wireCollection{networkCollection()} },
			shapes: []map[string]any{
				networkBase(), networkVLANOnlySteps()[0].config, networkGuardingAndRelaySteps()[0].config,
				networkGuardingAndRelaySteps()[4].config, networkNATSteps()[0].config, networkCorporateSteps()[2].config, networkDHCPSteps()[1].config, networkIPv6Steps()[0].config,
				networkIPv6Steps()[2].config, networkIPv6Steps()[6].config,
			},
			change: map[string]map[string]any{
				"ipv6_pd_interface":                           {"ipv6_pd_interface": "wan2"},
				"third_party_gateway":                         {"third_party_gateway": false, "subnet": "10.40.0.1/24"},
				"nat_outbound_ip_addresses.wan_network_group": {"nat_outbound_ip_addresses.wan_network_group": "WAN2"},
			},
			kept: keptByController(
				"dhcp_guarding.servers", "dhcp_server.ntp_servers", "ipv6_pd_interface", "subnet", "vlan"),
			trueWhenAbsent: "enabled internet_access_enabled", identity: "nat_outbound_ip_addresses.wan_network_group",
		},
		"unifi_ospf_router": {
			collections: func() []*wireCollection { return []*wireCollection{ospfRouterCollection()} },
			shapes: []map[string]any{ospfRouterBase(), merged(ospfRouterBase(), map[string]any{
				"interfaces": []any{map[string]any{
					"network_id": "net1", "authentication_type": "plain_text", "cost": 10, "dead_interval": 40,
					"hello_interval": 10, "priority": 1, "passive_interface": true,
				}},
				"areas": []any{map[string]any{"area_id": "0.0.0.1", "area_type": "stub", "name": "edge", "network_ids": []any{"net1"}}},
			})},
			wires:    map[string]string{"interfaces.network_id": "interfaces"},
			identity: "areas.area_id interfaces.network_id",
		},
		"unifi_port_forward": {
			collections: func() []*wireCollection { return []*wireCollection{portForwardCollection()} },
			shapes: []map[string]any{merged(portForwardFull(), map[string]any{
				"source_limiting": map[string]any{"enabled": true, "type": "firewall_group", "firewall_group_id": "group1"},
			}), portForwardFull()},
			change: map[string]map[string]any{
				"destination_ips.interface": {"destination_ips.interface": "wan2"}, "wan.interface": {"wan.interface": "wan2"},
			},
			identity: "destination_ips.interface",
			kept: keptByController("name", "wan", "wan.interface", "wan.port", "forward", "forward.ip", "forward.port",
				"source_limiting.firewall_group_id"),
		},
		"unifi_port_profile": {
			collections: func() []*wireCollection { return portProfileCollections()[:2] },
			shapes: []map[string]any{
				portProfileWith(nil), portProfileRates(1000), portProfileMode("custom", map[string]any{
					"forward": "customize", "tagged_networkconf_ids": []any{portProfileGuest},
				}), portProfileExcluded(portProfileIoT, portProfileGuest), portProfileFull(),
			},
			change: map[string]map[string]any{
				"tagged_vlan_mgmt": {"tagged_vlan_mgmt": "auto", "tagged_networkconf_ids": nil, "forward": "all"},
			},
			skip:  map[string]string{"op_mode": "it has one value"},
			wires: map[string]string{"tagged_networkconf_ids": "excluded_networkconf_ids"},
			kept: keptByController(
				"egress_rate_limit_kbps", "fec_mode", "multicast_router_networkconf_ids", "poe_mode", "speed", "stormctrl_type"),
		},
		"unifi_power_supervisor": {
			recreates:   "device_mac",
			collections: func() []*wireCollection { return []*wireCollection{powerSupervisorCollection()} },
			shapes:      []map[string]any{powerSupervisorBase(), powerSupervisorFull()},
			wires: map[string]string{
				"heartbeat_interval": "settings.heartbeat_interval", "silence_threshold": "settings.silence_threshold",
				"power_off_duration": "settings.power_off_duration",
			},
		},
		"unifi_qos_rule": {
			collections: func() []*wireCollection { return []*wireCollection{qosRuleCollection()} },
			shapes: []map[string]any{
				qosRuleBase(), qosRuleTo("APP", "app_ids", []any{589885}), qosRuleTo("APP_CATEGORY", "app_category_ids", []any{4}),
				qosRuleTo("IP", "ip_group_id", "group2"), qosRuleTo("IID", "iid", "::10/::ffff:ffff:ffff:ffff"),
				qosRuleTo("REGION", "regions", []any{"NZ"}), qosRuleTo("WEB", "web_domains", []any{"example.com"}),
				qosRuleTo("WEB", "web_group_id", "group3"),
				{
					"name": "guest limit", "objective": "PRIORITIZE",
					"source":      map[string]any{"matching_target": "CLIENT", "client_macs": []any{"00:00:5e:00:53:01"}},
					"destination": map[string]any{"matching_target": "ANY", "port_group_id": "group1"},
					"schedule":    map[string]any{"mode": "ONE_TIME_ONLY", "date": "2030-01-01", "time_range_start": "09:00", "time_range_end": "17:00"},
				},
				qosRuleFull(),
			},
			change: map[string]map[string]any{
				"source.matching_target": {
					"source.matching_target": "CLIENT", "source.network_ids": nil, "source.client_macs": []any{"00:00:5e:00:53:01"},
				},
				"destination.matching_target": {
					"destination.matching_target": "REGION", "destination.ips": nil, "destination.regions": []any{"NZ"},
				},
			},
			wires: map[string]string{
				"destination.port": "destination.port_matching_type", "destination.port_group_id": "destination.port_matching_type",
				"destination.matching_target": "destination.matching_target_type",
			},
		},
		"unifi_radius_profile": simple("radiusprofile", radiusProfileBase(), radiusProfileFull()).with(func(o *lifecycleObject) {
			o.identity = "acct_servers.ip acct_servers.port auth_servers.ip auth_servers.port"
			o.refused = "acct_server.ip auth_server.ip"
		}),
		"unifi_radius_user": radiusUserLifecycle(),
		"unifi_account":     radiusUserLifecycle(),
		"unifi_schedule_task": simple("scheduletask", scheduleTaskBase()).with(func(o *lifecycleObject) {
			o.skip = map[string]string{"action": "it has one value"}
			o.identity = "upgrade_targets.mac"
		}),
		"unifi_site": {
			collections: siteCollections,
			shapes:      []map[string]any{{"description": "Branch office"}},
			wires:       map[string]string{"description": "sitemgr"},
			deletes:     "delete-site",
		},
		"unifi_site_to_site_vpn": {
			collections: func() []*wireCollection { return []*wireCollection{siteToSiteVPNCollection()} },
			shapes: []map[string]any{siteToSiteVPNBase(), merged(siteToSiteVPNBase(), map[string]any{
				"pre_shared_key_wo": "placeholder-key-one", "pre_shared_key_wo_version": 1,
			}), siteToSiteVPNFull()},
			change: map[string]map[string]any{
				"pre_shared_key_wo": {"pre_shared_key_wo": "placeholder-key-two", "pre_shared_key_wo_version": 2},
			},
			reimport:       map[string]string{"pre_shared_key": readBack, "pre_shared_key_wo_version": readBack},
			trueWhenAbsent: "enabled",
		},
		"unifi_static_route": simple("routing", staticRouteBase(), staticRouteInterface(), staticRouteFull()).keeps("interface", "gateway_device", "next_hop"),
		"unifi_traffic_route": {
			collections: func() []*wireCollection { return trafficRouteCollections()[:2] },
			shapes: []map[string]any{
				{},
				trafficRouteSteps()[2].config, trafficRouteToRegions("NL", "DE"),
				trafficRouteTo(map[string]any{"ip": []any{trafficRouteIP("10.20.0.1", "443")}}),
			},
			wires: map[string]string{
				"destination.domain": "matching_target domains.domain", "destination.ip": "matching_target", "destination.region": "matching_target",
				"destination.ip.address": "ip_addresses.ip_or_subnet", "source.clients.mac": "target_devices.client_mac",
				"source.networks.id": "target_devices.network_id",
			},
			identity: "domains.domain ip_addresses.ip_or_subnet target_devices.client_mac target_devices.network_id",
		},
		"unifi_vpn_client": {
			collections: func() []*wireCollection { return []*wireCollection{networkCollection()} },
			shapes:      []map[string]any{vpnClientManual(nil), vpnClientFileSteps()[0].config, vpnClientWriteOnlySteps()[0].config, vpnClientManualSteps()[2].config},
			change: map[string]map[string]any{
				"wireguard.private_key_wo": {"wireguard.private_key_wo": "write-only-key-2", "wireguard.private_key_wo_version": 2},
			},
			kept: keptByController("wireguard.dns_servers"),
			wires: map[string]string{
				"wireguard.configuration": "wireguard_client_preshared_key wireguard_client_preshared_key_enabled x_wireguard_private_key",
			},
			reimport: map[string]string{
				"wireguard.configuration": fromFile, "wireguard.peer": fromFile, "wireguard.dns_servers": fromFile,
				"wireguard.preshared_key": fromFile, "wireguard.preshared_key_enabled": fromFile,
				"wireguard.private_key": readBack, "wireguard.private_key_wo_version": readBack,
			},
			trueWhenAbsent: "enabled",
		},
		"unifi_vpn_server": {
			collections: func() []*wireCollection { return vpnServerCollections()[:1] },
			shapes: []map[string]any{
				vpnServerWireguard(nil), vpnServerL2TPSteps()[2].config, vpnServerOpenVPNSteps()[2].config,
				vpnServerWireguardSteps()[2].config,
			},
			kept:           keptByController("radiusprofile_id"),
			trueWhenAbsent: "enabled",
		},
		"unifi_wan": {
			collections: func() []*wireCollection { return []*wireCollection{networkCollection()} },
			shapes:      []map[string]any{wanWith(nil), wanWith(wanFullBlocks()), wanFlatSteps()[2].config, wanFlatSteps()[6].config, wanFlatSteps()[8].config},
			wires:       map[string]string{"networkgroup": "attr_hidden_id"},
			identity:    "wan_dhcp_options.optionNumber wan_dhcpv6_options.optionNumber", trueWhenAbsent: "enabled",
			kept: keptByController("dns.primary", "upnp.wan_interface"),
		},
		"unifi_wan_sla": {
			collections: func() []*wireCollection { return []*wireCollection{wanSlaCollection()} },
			shapes:      []map[string]any{wanSlaBase(), wanSlaFull()},
			identity:    "monitors.type monitors.target",
		},
		"unifi_wireguard_peer": {
			collections: func() []*wireCollection { return []*wireCollection{wireguardPeerCollection()} },
			shapes: []map[string]any{merged(wireguardPeerBase(), map[string]any{
				"allowed_ips": []any{"10.20.0.0/24", "10.21.0.0/24"}, "preshared_key": wireguardPeerPSK,
			})},
			skip:   map[string]string{"network_id": "the fake controller has one VPN server"},
			handle: "net1:" + wireguardPeerID,
		},
		"unifi_wlan": {
			collections: func() []*wireCollection { return []*wireCollection{wlanCollection(), apGroupCollection()} },
			shapes: []map[string]any{
				merged(wlanBase(), map[string]any{"passphrase_wo": "correct-horse", "passphrase_wo_version": 1}),
				merged(wlanBase(), map[string]any{
					"passphrase": "correct-horse", "roaming_assistant_na_rssi": -70, "roaming_assistant_6e_rssi": -71,
					// enhanced_iot, which the derived shape turns on, fixes these.
					"dtim_ng": 2, "iapp_enabled": false, "pmf_mode": "optional", "wpa3_support": false, "wpa3_transition": false,
				}),
			},
			change: map[string]map[string]any{
				"passphrase_wo":                  {"passphrase_wo": "battery-staple", "passphrase_wo_version": 2},
				"wlan_band":                      {"wlan_band": "5g", "wlan_bands": []any{"5g"}},
				"wlan_bands":                     {"wlan_band": "5g", "wlan_bands": []any{"5g"}},
				"private_preshared_keys_enabled": {"private_preshared_keys_enabled": false, "private_preshared_keys": nil},
			},
			wires: map[string]string{
				"enhanced_iot": "dtim_ng iapp_enabled pmf_mode wpa3_support wpa3_transition", "schedule": "schedule_enabled",
				"schedule.day_of_week": "schedule_with_duration.start_days_of_week",
			},
			kept:           keptByController("private_preshared_keys", "vlan"),
			trueWhenAbsent: "iapp_enabled",
			reimport:       map[string]string{"passphrase": readBack, "passphrase_wo_version": readBack},
			identity:       "private_preshared_keys.networkconf_id schedule_with_duration.start_days_of_week schedule_with_duration.start_hour schedule_with_duration.start_minute",
		},
		"unifi_wlan_group": simple("wlangroup", map[string]any{"name": "lab-wlans"}),
	}
	for section, second := range map[string]string{
		"auto_speedtest": "", "connectivity": "", "country": "", "dashboard": "", "device_supervision": "", "doh": "", "dpi": "",
		"ether_lighting": "", "global_ap": "", "global_nat": "", "global_network": "", "global_switch": "", "guest_access": "",
		"igmp_snooping": "", "ips": "ips_suppression", "ipsec": "", "lcm": "", "locale": "", "magic_site_to_site_vpn": "",
		"mdns": "", "mgmt": "", "netflow": "", "network_optimization": "", "ntp": "", "radio_ai": "", "radius": "", "snmp": "",
		"ssl_inspection": "", "syslog": "", "teleport": "", "traffic_flow": "", "usg": "usg_geo", "usw": "",
	} {
		object := objects["unifi_setting."+section]
		object.collections = func() []*wireCollection {
			key := section
			if key == "syslog" {
				key = "rsyslogd"
			}
			var stored map[string]any
			if key == "mgmt" {
				stored = map[string]any{"x_mgmt_key": "0123456789abcdef0123456789abcdef"}
			}
			docs := []map[string]any{settingDoc(key, stored)}
			if second != "" {
				docs = append(docs, settingDoc(second, nil))
			}
			return []*wireCollection{settingCollection(docs...)}
		}
		objects["unifi_setting."+section] = object
	}
	for section, identity := range map[string]string{
		"dashboard": "widgets.name", "doh": "custom_servers.server_name", "ether_lighting": "network_overrides.key speed_overrides.key",
		"global_switch": "acl_l3_isolation.source_network", "igmp_snooping": "querier_addresses.network_id querier_addresses.mac", "ips": "alerts.gid alerts.id alerts.tracking.direction alerts.tracking.mode alerts.tracking.value " +
			"honeypot.network_id honeypot.version whitelist.direction whitelist.mode whitelist.value",
		"mdns": "custom_services.name predefined_services.code", "mgmt": "x_ssh_keys.name x_ssh_keys.type x_ssh_keys.key", "radio_ai": "channels_blacklist.radio channels_blacklist.channel channels_blacklist.channel_width radios_configuration.radio",
	} {
		object := objects["unifi_setting."+section]
		object.identity = identity
		objects["unifi_setting."+section] = object
	}
	usg := objects["unifi_setting.usg"]
	usg.shapes = []map[string]any{{"usg": map[string]any{"geo_ip_filtering_countries": "AQ", "upnp_wan_interface": "WAN"}}}
	usg.change = map[string]map[string]any{
		"usg.geo_ip_filtering_countries": {"usg.geo_ip_filtering_countries": "NZ"},
		"usg.upnp_wan_interface":         {"usg.upnp_wan_interface": "WAN2"},
	}
	usg.wires = map[string]string{
		"usg.geo_ip_filtering_block": "ip_filtering.action", "usg.geo_ip_filtering_enabled": "ip_filtering.enabled",
		"usg.geo_ip_filtering_traffic_direction": "ip_filtering.traffic_direction",
		"usg.geo_ip_filtering_countries":         "ip_filtering.countries",
	}
	objects["unifi_setting.usg"] = usg
	lights := objects["unifi_setting.ether_lighting"]
	lights.shapes = []map[string]any{{"ether_lighting": map[string]any{
		"speed_overrides": []any{map[string]any{"key": "FE", "raw_color_hex": "00ff00"}},
	}}}
	lights.change = map[string]map[string]any{
		"ether_lighting.speed_overrides.key": {"ether_lighting.speed_overrides.key": "GbE"},
	}
	objects["unifi_setting.ether_lighting"] = lights
	mdns := objects["unifi_setting.mdns"]
	mdns.shapes = []map[string]any{{"mdns": map[string]any{"mode": "custom"}}}
	mdns.change = map[string]map[string]any{
		"mdns.custom_services.address": {"mdns.custom_services.address": "_other._udp"},
	}
	objects["unifi_setting.mdns"] = mdns
	return objects
}

// simple is a resource with a v1 collection of its own.
func simple(collection string, shapes ...map[string]any) lifecycleObject {
	return lifecycleObject{
		collections: func() []*wireCollection { return []*wireCollection{restCollection("default", collection)} },
		shapes:      shapes,
	}
}

func radiusUserLifecycle() lifecycleObject {
	object := simple("account", radiusUserBase(), radiusUserFull()).keeps("tunnel_config_type")
	object.collections = func() []*wireCollection {
		return []*wireCollection{restCollection("default", "account"), radiusUserNetworks()}
	}
	return object
}

// Reasons more than one object gives.
const (
	notCleared      = "the controller keeps it"
	generatedConfig = "the controller holds only the FRR configuration they make"
	readBack        = "a write-only value is configured, and an import reads the plain one"
	fromFile        = "the controller does not say that a file set it"
)

func keptByController(paths ...string) map[string]string {
	kept := map[string]string{}
	for _, path := range paths {
		kept[path] = notCleared
	}
	return kept
}

// replacedBy names the attributes whose change replaces the object.
func (o lifecycleObject) replacedBy(paths string) lifecycleObject {
	o.recreates = paths
	return o
}

func (o lifecycleObject) keeps(paths ...string) lifecycleObject {
	o.kept = keptByController(paths...)
	return o
}

func (o lifecycleObject) with(change func(o *lifecycleObject)) lifecycleObject {
	change(&o)
	return o
}

func qosRuleTo(target, member string, value any) map[string]any {
	return merged(qosRuleBase(), map[string]any{"destination": map[string]any{"matching_target": target, member: value}})
}

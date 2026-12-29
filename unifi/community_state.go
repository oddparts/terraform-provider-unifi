package unifi

// ubiquiti-community/unifi nests what this schema keeps flat. Our own state has
// none of those groups, so these rewrites leave it alone.

// lift moves every member of the object at key up, naming it prefix+member.
func lift(object map[string]any, key, prefix string) {
	nested, ok := object[key].(map[string]any)
	if !ok {
		return
	}
	delete(object, key)
	for name, value := range nested {
		object[prefix+name] = value
	}
}

func rename(object map[string]any, from, to string) {
	if value, ok := object[from]; ok {
		delete(object, from)
		object[to] = value
	}
}

func objectAt(object map[string]any, key string) map[string]any {
	nested, _ := object[key].(map[string]any)
	return nested
}

// liftGroups lifts each key under its own name, as in qos_rate_max_up.
func liftGroups(keys ...string) func(map[string]any) {
	return func(state map[string]any) {
		for _, key := range keys {
			lift(state, key, key+"_")
		}
	}
}

func communityFirewallRule(state map[string]any) {
	lift(state, "source", "src_")
	lift(state, "destination", "dst_")
	liftGroups("icmp", "state")(state)
}

func communityNetwork(state map[string]any) {
	for _, server := range []string{"dhcp_server", "dhcp_v6_server"} {
		if object := objectAt(state, server); object != nil {
			liftGroups("dns", "ntp")(object)
		}
	}
	lift(state, "ipv6", "ipv6_")
	lift(state, "ipv6_pd", "ipv6_pd_")
	lift(state, "ipv6_ra", "ipv6_ra_")
	rename(state, "ipv6_ra_enabled", "ipv6_ra")
}

func communityPortProfile(state map[string]any) {
	liftGroups("dot1x", "egress_rate_limit", "lldpmed", "port_security", "stormctrl")(state)
	rename(state, "egress_rate_limit_enabled", "egress_rate_limit_kbps_enabled")
	liftGroups("stormctrl_bcast", "stormctrl_mcast", "stormctrl_ucast")(state)
}

func communityVPNServer(state map[string]any) {
	if openvpn := objectAt(state, "openvpn"); openvpn != nil {
		liftGroups("ca", "server", "shared_client")(openvpn)
	}
}

func communityWAN(state map[string]any) {
	if object := objectAt(state, "dhcpv6"); object != nil {
		liftGroups("pd")(object)
	}
	if object := objectAt(state, "dns"); object != nil {
		liftGroups("ipv6")(object)
	}
	lift(state, "dslite", "wan_dslite_")
}

func communityWLAN(state map[string]any) {
	liftGroups("ap_group", "radius", "roaming_assistant_6e", "roaming_assistant_na", "wpa", "wpa3")(state)
	schedules, _ := state["schedule"].([]any)
	for _, schedule := range schedules {
		if object, ok := schedule.(map[string]any); ok {
			liftGroups("start")(object)
		}
	}
}

func communitySetting(state map[string]any) {
	if mgmt := objectAt(state, "mgmt"); mgmt != nil {
		lift(mgmt, "ssh", "ssh_")
		lift(mgmt, "auto_upgrade", "auto_upgrade_")
		rename(mgmt, "auto_upgrade_enabled", "auto_upgrade")
	}
	if syslog := objectAt(state, "syslog"); syslog != nil {
		lift(syslog, "netconsole", "netconsole_")
		lift(syslog, "this_controller", "this_controller_")
		rename(syslog, "this_controller_enabled", "this_controller")
	}
	if usg := objectAt(state, "usg"); usg != nil {
		liftGroups("geo_ip_filtering", "offload", "tcp", "udp", "upnp")(usg)
	}
	if ips := objectAt(state, "ips"); ips != nil {
		lift(ips, "suppression", "suppression_")
	}
	if mdns := objectAt(state, "mdns"); mdns != nil {
		if codes, ok := mdns["predefined_services"].([]any); ok {
			for i, code := range codes {
				if name, ok := code.(string); ok {
					codes[i] = map[string]any{"code": name}
				}
			}
		}
	}
	rename(state, "etherlighting", "ether_lighting")
	if lighting := objectAt(state, "ether_lighting"); lighting != nil {
		for list, key := range map[string]string{"network_overrides": "network", "speed_overrides": "speed"} {
			overrides, _ := lighting[list].([]any)
			for _, override := range overrides {
				if object, ok := override.(map[string]any); ok {
					rename(object, key, "key")
					rename(object, "color", "raw_color_hex")
				}
			}
		}
	}
}

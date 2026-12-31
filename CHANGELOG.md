# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

## [v0.119.0] - 2026-12-31

### ✨ Added

- **`unifi_firewall_policy_order` sets the order of the firewall policies
  between two zones.** It replaces chains of `depends_on`. Policies it does not
  list keep their side of the predefined policies and their order among
  themselves, a reorder in the UI shows up in the plan, and destroying it leaves
  the order alone.
- **`unifi_firewall_policy` can match by MAC address, region and domain
  group**: `macs` and `regions` in `source`, `regions` and `web_group_id` in
  `destination`. They could only be read. A policy that already matches one
  of these and does not name it plans no change.
- **Data sources `unifi_device`, `unifi_wlan`, `unifi_firewall_group`,
  `unifi_wan` and `unifi_vpn_server`** look up an existing object by ID or
  name (also by `mac` for a device and `networkgroup` for a WAN). Passphrases,
  keys and passwords are not returned.
- **List resources for `unifi_nat`, `unifi_content_filtering`,
  `unifi_ospf_router` and `unifi_hotspot_package`**, so `terraform query` can
  find existing ones to import.
- **Actions `unifi_device_restart`, `unifi_device_locate`,
  `unifi_device_upgrade` and `unifi_port_power_cycle`** send one command to an
  adopted device. Each command is sent once and the action returns when the
  controller accepts it.
- **New resource `unifi_qos_rule`** manages QoS rules: which clients or
  networks and which traffic a rule covers, its limits in kilobits per second
  or its priority, the WAN or VPN it applies to and a schedule. The controller
  puts a new rule last and `index` is read-only. It needs a gateway that
  supports QoS rules.
- **New resource `unifi_wan_sla`** manages WAN SLA profiles: the ICMP and DNS
  monitors that probe a WAN, their latency, jitter and loss thresholds, and how
  many must fail before the WAN counts as down. The new `sla_profile_id` on
  `unifi_wan` chooses the profile a WAN uses. Removing it keeps the profile.
- **New resource `unifi_acl_rule`** manages the ACL rules that switches apply,
  by hardware address, network, IP address or port. Without a `rule_index` the
  provider puts a new rule after the site's last one. An empty list matches any
  network or address.

### 🔄 Changed

- **Changing a `unifi_nat` to `MASQUERADE` now removes `ip_address` from the
  rule.** The update sent the old address again.
- **A data source that finds an object by `name` fails when several have that
  name.** It returned the first, so `unifi_network` could give a WAN for a LAN of
  the same name. This applies to `unifi_network`, `unifi_ap_group`,
  `unifi_client_qos_rate`, `unifi_dns_record`, `unifi_port_profile`,
  `unifi_radius_profile` and `unifi_radius_user`. A configuration that relied on
  the first match must use `id` with `unifi_network`, or give the objects names of
  their own.
- **A `name=` import of `unifi_wlan` or `unifi_site` fails when two share the
  name, and names their IDs.** It took the first. For `unifi_firewall_zone` the
  error now names the IDs too.
- **Changing `multicast_dns` from off to on outside Terraform now shows as drift
  on `unifi_network`.** A change from on to off is still not shown, because some
  gateways always report it as off.
- **`unifi_network`, `unifi_wan`, `unifi_vpn_client`, `unifi_vpn_server` and
  `unifi_site_to_site_vpn` refuse a network of another kind.** The controller
  keeps them all in one place, so a WAN could be imported as a `unifi_network`
  and then changed or deleted as one. The error names the resource to use. If
  such a network is already in your state, refresh fails until you take it out
  with `terraform state rm`, which leaves the network alone. `unifi_vpn_client`
  also refuses OpenVPN clients, and `unifi_site_to_site_vpn` anything but IPsec.
- **A `name=` import of `unifi_network` or `unifi_wan` looks only at that kind,
  and fails when two share the name.** It took the first network of any kind.
- **Updating a `unifi_port_profile` whose `tagged_vlan_mgmt` is `custom` without
  a network list keeps the networks excluded on the controller.** The update
  sent an empty list, which let every network through.
- **`port_override.tagged_networkconf_ids` on `unifi_device` now takes
  effect.** It was accepted and ignored with a warning. The provider now writes
  it as `tagged_vlan_mgmt = "custom"` and the matching exclusion list, or
  `block_all` for an empty set, and reads it back, so a change in the UI or a
  network added later shows in the plan. Before you upgrade, check every port
  that sets it: the next apply changes which VLANs the port carries, including
  on the uplink you manage the switch through. An ID that the port cannot tag
  (its native network, a network without a VLAN, one that does not exist) now
  fails the apply. Setting `excluded_networkconf_ids`, or a `tagged_vlan_mgmt`
  or `forward` that disagrees with the list, on the same port fails at plan
  time.
- **The debug log no longer holds the user name, or a login or query that is
  part of `api_url`.** Error messages leave those parts of an address out too.
- **A provider argument that is not known during the plan is refused.** The
  environment or the default took its place, so an `api_url` that came from
  another resource could send the API key to the controller in `UNIFI_API`.
  Apply what the value comes from first, with `-target`.
- **`authentication_type` of an interface of `unifi_ospf_router` now accepts
  only `off`, `plain_text` and `md5`.** The controller refuses any other value,
  which came up only during the apply. The documentation named no values.
- **An empty `upload_file_name` on `unifi_bgp` now fails the plan.** The
  controller refuses it, which came up only during the apply.
- **An empty `passphrase_wo`, `pre_shared_key_wo` or `private_key_wo` is
  refused**, also when the value is known only during the apply. It sent
  nothing and used up the new `_wo_version`, so the old secret stayed in use and
  the corrected value was not sent either. Where no secret is needed, use `null`.
- **State written by this version cannot be read by an earlier one.** The
  schema or identity version of nearly every resource rises. Back up the state
  before upgrading.
- **With `allow_insecure`, requests now go through the proxy that
  `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` name**, as they already did
  without it. If the controller must be reached directly, list it in
  `NO_PROXY`.
- **A redirect to another host name, or from https to http, is now refused**,
  because it would carry the API key or password there. Set `api_url` to the
  address the controller redirects to.
- **An update now sends only what changed since the last refresh.** It used to
  send every configured attribute, so a setting someone changed in the UniFi
  UI between the plan and the apply was put back. If the controller holds
  another value than the configuration for something the update did not
  change, the apply warns and the next plan shows it.
  On `unifi_device` this holds for each setting of a port, outlet or radio.
- **A write-only secret (`passphrase_wo`, `pre_shared_key_wo`,
  `private_key_wo`) is now sent on an update only when its `_wo_version`
  changes, or when it replaces the ordinary attribute.** It went out with every
  update, which undid a password changed in the UI. If you rotate one without
  `_wo_version`, set that attribute and raise it with each new value; without
  it, an update warns that the secret was not sent.
- **`unifi_setting` writes only the members the configuration sets, and only
  when they change.** Every apply wrote every section again, also one that had
  left the configuration. Taking a section over used to switch off what the
  configuration did not name in `syslog`, `auto_speedtest` and `dpi`, and to
  reset `enabled`, `sync` and `touch_event` in `lcm`. They now keep the value the
  controller has. If you rely on one of those defaults, set it.
- **A `unifi_wan` that takes over an existing WAN no longer enables it.** The
  uplink stays off if it was off, until `enabled = true` is set.
- **An update that would lose settings the provider does not manage now fails
  before it writes anything.** This happens when several list entries that look
  the same change in one apply, or when the controller shows only a mask for a
  secret. Changing one such entry at a time works, and so does a new secret on an
  entry that can be told apart.
- **`internet_access = false` on a VLAN-only `unifi_network` is now refused at
  plan time.** The controller ignores it there, so the network kept its access
  while the state said otherwise. A network whose state already says `false`
  gets a warning and an empty plan. Remove the attribute, and block the
  network on its own gateway. Other values that such a network ignores still
  warn, now also a `false` or `0` and also when `purpose` is left out.
- **`unifi_wlan` and `unifi_dns_record` now fail an update when the
  controller accepts a configured value and stores something else.** The
  apply used to report success with the configured value in state, and the
  next plan proposed it again. The error names the attribute, and state
  holds what the controller stored. When the object is being created this is
  a warning, so that Terraform does not plan to replace it.
- **The same now holds for** `unifi_ap_group`, `unifi_bgp`, `unifi_client`,
  `unifi_client_qos_rate`, `unifi_content_filtering`, `unifi_device`,
  `unifi_dhcp_option`, `unifi_dpi_app`, `unifi_dpi_group`, `unifi_dynamic_dns`,
  `unifi_firewall_group`, `unifi_firewall_policy`, `unifi_firewall_rule`,
  `unifi_firewall_zone`, `unifi_hotspot_op`, `unifi_hotspot_package`,
  `unifi_nat`, `unifi_network`, `unifi_ospf_router`, `unifi_port_forward`,
  `unifi_port_profile`, `unifi_power_supervisor`, `unifi_radius_profile`,
  `unifi_radius_user`, `unifi_schedule_task`, `unifi_site`,
  `unifi_site_to_site_vpn`, `unifi_static_route`, `unifi_traffic_route`,
  `unifi_vpn_client`, `unifi_vpn_server`, `unifi_wan`,
  `unifi_wireguard_peer` and `unifi_wlan_group`. Removing an optional
  attribute the provider cannot clear is reported the same way, by name,
  where it failed with "Provider produced inconsistent result".
- **`unifi_site_to_site_vpn` reads `pre_shared_key` back.** A key changed on
  the controller is now shown as a change, and an import finds the key.
  With `pre_shared_key_wo`, the first apply after an import takes the key
  back out of state.
- **Changing the type of a `unifi_vpn_server` now replaces it.** Most changes
  between `wireguard`, `l2tp` and `openvpn` had no effect, and a server that
  did become a WireGuard one kept the port of its old type. Its ID changes,
  and `unifi_wireguard_peer` resources that use it are replaced too.
- **Removing `servers` from the `dns` block of `unifi_vpn_server` now removes
  them from the controller.** It used to leave them there and fail the apply.
- **Removing `preshared_key` from `unifi_vpn_client` now turns the preshared
  key off**, unless `preshared_key_enabled` is set. The controller cannot
  forget the key itself, and the apply used to fail.
- **A `unifi_vpn_client` configuration file without a preshared key now turns
  the preshared key off**, unless `preshared_key` or `preshared_key_enabled` is
  set. The tunnel kept using the key of the file before it.
- **A `unifi_vpn_client` with a configuration file now shows a peer, preshared
  key or DNS server that someone changed in the UniFi UI**, and the next apply
  restores the file. The first plan after an upgrade can show such a change.
- **`unifi_client` shows `network_id` and `fixed_ap_mac` as unset when their
  switch is off in the UniFi UI.** State showed the value the controller keeps
  but does not use, so the plan was empty. The next apply turns the configured
  one on. The client data sources leave out such values too, and `network_id`
  there is the network the client is on.
- **Removing `network_id` from a `unifi_radius_user` that sets no `vlan` now
  removes the VLAN it came with.** Network 10 cannot remove a VLAN and refuses
  the update.
- **Removing `acct_server` or `auth_server` blocks from
  `unifi_radius_profile` now removes the servers from the controller.** It used
  to leave them there and fail the apply.
- **Filtering the `unifi_client` list by `network_name` now fails when the
  controller does not say who is connected.** It returned no clients.
- **A `unifi_device` `port_override` block without `op_mode` no longer plans
  one.** The plan showed `switch` on a create, and could show another port's
  mode on an update, which then failed. It now shows "known after apply" and
  the port keeps its mode.
- **Removing a `port_override` block from `unifi_device` now removes that
  port's override from the device**, and the port returns to its default
  settings. It used to leave state and stay on the controller. Ports that no
  block has named are not touched, and neither is a port that an import put in
  state and no apply has declared. Before you upgrade, check that no block you
  have already deleted from the configuration is still waiting for an apply.
- **Taking an outlet out of `outlet_overrides` on `unifi_device`, or removing
  the attribute, now resets the outlets an earlier apply declared.** They lose
  their name and other settings, and stay on or off as they are. Removing the
  attribute used to change nothing. An outlet that no apply has declared since the
  upgrade or an import is not touched. `outlet_overrides = []` still resets
  every outlet, which turns them all on.
- **Two `outlet_overrides` entries of a `unifi_device` with the same `index`
  are refused at plan time.**
- **`outlet_overrides` in state now lists only the outlets you declare.** It
  still lists every outlet of the device when you leave the attribute out.
- **A `port_override` deleted outside Terraform now shows as drift** and is
  written again. State used to keep it as if it were still there.
- **`unifi_device` refuses blocks it cannot tell apart at plan time**: two
  `port_override` blocks with one `index`, two `radio_table` entries with one
  `name`, and an entry without a `name`. One block of a pair used to win without
  a word, and an entry without a name was never sent.
- **`dfs` in a `radio_table` entry of `unifi_device` now gives a warning.** The
  controller discards it.
- **After an upgrade to Network 11, `unifi_firewall_policy` finds its new ID
  on the next refresh**, by name, action, zones and what it matches, instead
  of stopping with `Stale Pre-Network-11 ID`. State must hold the names of its
  zones for that: every apply with this version records them, so run
  `tofu apply -refresh-only` before you upgrade the controller. A policy whose
  zones are not known, or that no policy or more than one matches, still stops
  the refresh and has to be imported again.
- **A `unifi_firewall_policy_order` with a zone or policy the provider cannot
  find after an upgrade to Network 11 now stops the refresh with
  `Stale Pre-Network-11 ID` and keeps its state.** It used to drop those
  policies from the order. It also stops if the policies turn out to be between
  different zones.
- **Creating a `unifi_bgp` on a site that already has a BGP configuration
  fails.** The create replaced that configuration. The error gives the ID to
  import it by.
- **`config` of `unifi_bgp` is now sensitive**, because an FRRouting
  configuration can hold neighbor passwords. Plans show `(sensitive value)`
  instead of the text, and an output that uses it needs `sensitive = true`.
  State still holds it in plain text.
- **An address range with `ports` in the `destination` of a
  `unifi_traffic_route` is refused at plan time.** The controller cannot limit
  a range to ports. The provider dropped them, and the route took all traffic
  to the range. Write the range as subnets, which can have ports, or remove
  `ports`.
- **Removing `source_limiting` or `wan.ip_address` from a
  `unifi_port_forward` now lifts the limit.** It stayed on the controller and
  the apply failed. The rule is then open to every source, or to every address
  of the WAN.
- **Importing a `unifi_bgp` with an ID that is not the site's fails.** It used
  to import the configuration of the site instead.

### 🔒 Fixed

- **An object that `terraform query` finds on another site can be imported by
  its identity.** The identity held the ID alone, so the import looked for the
  object on the provider's own site.
- **Updating a `unifi_ospf_router` no longer brings back an authentication key
  that was replaced or removed in the UniFi UI.** The update sent the key from
  state. If the controller hides a key, the update now fails instead of
  overwriting it.
- **An IPv6 subnet in the `destination` of a `unifi_traffic_route` is now sent
  as IPv6.** It was sent as IPv4.
- **`allow_insecure = false` and `cloud_connector = false` now win over
  `UNIFI_INSECURE` and `UNIFI_CLOUD_CONNECTOR`.** The environment applies only
  when the argument is left out. A configuration that says `false` and relied
  on the variable must drop the argument.
- **An update of a list no longer drops the settings of its elements that the
  provider does not manage.** The controller replaces a list whole, so adding a
  RADIUS server or an OSPF interface erased what the UI or a newer controller
  had stored on the others. Each element now keeps its own, whatever the order,
  and a removed one goes.
- **A `unifi_vpn_server` without exactly one of `wireguard`, `l2tp` and
  `openvpn` is refused at plan time.** Two of them passed, and all but one were
  ignored.
- **A `unifi_vpn_client` with both `peer` and `configuration` is refused at plan
  time.** The peer was ignored.
- **Adding a `unifi_radius_profile` server without an `ip` is refused at plan
  time.** The controller refused it during the apply. A stored server without
  one still plans no change.
- **The data source `unifi_client_info` can be read again.** Since v0.118.0
  every read failed with "Value Conversion Error" on `usage_bytes`.
- **A `unifi_vpn_client` with neither `peer` nor `configuration` is refused at
  plan time.** Removing `configuration` applied without an error, left the
  tunnel as it was and planned the same change again.
- **Importing a VLAN-only `unifi_network` with manual settings no longer plans a
  change of `setting_preference`.**
- **Importing a `unifi_network` with an outbound NAT entry that has no address
  no longer plans a change.** The address was read as an empty string.
- **Updating a `unifi_wlan` no longer turns on a minimum data rate that is
  off.** Every update did, when the configuration set no rate and the controller
  still held one.
- **Updating a `unifi_client` no longer turns on a fixed access point, fixed
  IP, DNS record or network override that is off on the controller.** The
  controller keeps the value of a switch that is off, and renaming such a client
  turned the switch on.
- **A valid value is no longer refused with "Controller Pattern Match Timeout".**
  When several checks started at once after a pause of some seconds, the engine
  could give one a time limit that had already passed. The provider also gave a
  check only 250 ms, which a loaded host can exceed on a short MAC address. It is
  2 seconds now.
- **A `unifi_firewall_policy` schedule that changes from `time_all_day` to a
  time range now takes effect.** The flag stayed on when it was removed from the
  configuration, and the controller then ignores the range.
- **Listing `unifi_network`, `unifi_vpn_client` or `unifi_vpn_server` with
  `terraform query` returns only that kind.** Each returned every LAN, WAN and
  VPN of the site.
- **`ike_encryption`, `ike_hash` and `ike_dh_group` of
  `unifi_site_to_site_vpn` now take effect on UniFi OS gateways.** Those
  gateways ignored a configured `ike_dh_group` and used group 14, and ignored
  the other two once the tunnel had been saved in the UI. A configured
  `ike_dh_group` that never took effect is planned once, and applying it changes
  the tunnel's IKE proposal, so check that the peer accepts it. `ike_encryption`
  and `ike_hash` may plan a change too, where the gateway was using another value
  than the configured one. Tunnels that configure none of the three plan nothing.
- **Changing `ike_encryption` or `ike_hash` of a `unifi_site_to_site_vpn` now
  shows that an unconfigured `esp_encryption` or `esp_hash` changes too.** The
  controller makes them follow, and the state kept the old value until the next
  refresh.
- **Changing the `matching_target` of a `unifi_firewall_policy`, or going from
  `ip_group_id` to `ips` or back, now removes the old match.** Every later
  update kept sending it, and a policy moved from a group to addresses was
  still sent as a match by group.
- **An imported `unifi_wlan` the controller stores without `iapp_enabled` or a
  user group can be updated.** The import read them as `false` and `""`, which
  the controller does not accept, so the first apply failed with "WLAN Not
  Stored As Configured". `user_group_id` is now optional: without it the
  controller uses the site's default group.
- **`unifi_radius_user` and `unifi_account` without a VLAN can be updated.**
  The controller refused every such update with `api.err.InvalidValue`.
- **State from `ubiquiti-community/unifi` 0.70.2 now loads.** It failed to
  plan with "Resource instance managed by newer provider version". See the
  moving guide for the resources and arguments that differ.
- **`unifi_traffic_route` can now change what it matches.** Going from one
  kind of `destination` to another, or removing it, left the old one on the
  controller, where an address or region outranked the new kind. A removed
  `source` entry, `next_hop` or `description` stayed too.
- **Updating `unifi_traffic_route` keeps the ports a domain has on the
  controller**, which the resource has no attribute for.
- **`allow_existing` in `unifi_client` works again.** It is on by default,
  and a create for a device the controller has already seen takes that client
  over, keeping what the configuration does not set. Since v0.106.0
  the attribute had no effect and such a create failed with
  `api.err.MacUsed`. Destroying the resource still forgets the client, unless
  `skip_forget_on_destroy` is set.
- **Updating `unifi_client` no longer writes `hostname` and `last_ip`
  back.** Both are the controller's to report, and the update sent what the
  last refresh had read.
- **`groups = []` and an empty `qos_rate` `id` or `name` in `unifi_client`
  no longer fail the apply or come back as a change.**
- **`unifi_vpn_client` can be updated when its configuration file has no
  preshared key**, and replacing the file with a `peer` now sends that peer.
  The first failed after the create, and the second sent the file's peer again.
- **A malformed `private_key` in `unifi_vpn_server` is now refused before the
  server is created.** The apply used to fail after creating it.
- **Changing `private_key` in `unifi_vpn_server` now updates `public_key` in
  the same apply.** State kept the old one until the next refresh, and so did
  everything that referred to it.
- **Updating a WireGuard `unifi_vpn_server` whose private key the login may not
  see no longer gives it a new key.**
- **Updating a `unifi_client` that sets no `groups` or `qos_rate` no longer
  clears them.** Groups given to the client in the UniFi UI were removed.
- **Taking over an existing client with `unifi_client` no longer unblocks
  it**, unless the configuration sets `blocked = false`.
- **A `unifi_wireguard_peer` found by `terraform query` can be imported.** Its
  identity held only the ID, and now has `network_id` and `site` too.
- **Dropping the last DNS server from the configuration file of a
  `unifi_vpn_client` now fails with a message that says what to do.** The
  controller cannot remove it, and the change was lost without a word.
- **Importing `unifi_vpn_client` reads the private key and the preshared key**
  when the login may see them, so the next plan does not set them again.
- **Empty strings, lists and blocks in `unifi_traffic_route`, ranges listed
  before addresses, and spaces in a range no longer fail the apply.**
- **A `unifi_network` can stop being `vlan-only`.** Changing `purpose`, or
  turning `third_party_gateway` off, wrote `vlan-only` again unless the
  configuration set both. The plan now shows both attributes change.
- **Removing an address list or string from a `unifi_network` now clears it
  on the controller**: `dns_servers`, `wpad_url`, `tftp_server` and
  `unifi_controller` of `dhcp_server`, `dns_servers` and `lease` of
  `dhcp_v6_server`, and `servers` of `dhcp_relay`. Shortening `dns_servers`
  of `dhcp_v6_server` or `servers` of `dhcp_guarding` now drops the rest,
  which used to stay.
- **`nat_outbound_ip_addresses` on a `unifi_network` now works.** Setting it
  failed the apply, and so did updating a network that had such addresses
  from the UniFi UI.
- **`mac_override_enabled` and `single_network_lan` on a `unifi_wan` are now
  sent.** The provider warned about both and dropped them.
- **Setting one member of a `unifi_wan`'s `provider_capabilities` no longer
  writes 0 for the other.**
- **Removing `ip_aliases`, `dns.secondary`, `dns.ipv6_primary`,
  `dns.ipv6_secondary`, a `smartq` rate or the `dhcp` or `dhcpv6` options from
  a `unifi_wan` now clears them**, and `ip_aliases = []` no longer plans a
  change forever.
- **`""` for `dns.ipv6_primary` or `dns.ipv6_secondary` on a `unifi_wan` no
  longer fails the update.**
- **Changing `outlet_overrides` on a `unifi_device` now sends the outlets as
  planned.** An update could send the stored ones, and an outlet that left
  out a member could take another outlet's value.
- **Declaring one outlet in `outlet_overrides` on `unifi_device` no longer
  resets the others.** Outlets you left out lost their name, and those that
  were off turned on.
- **`relay_state = false` and `cycle_enabled = false` in `outlet_overrides`
  are now sent.** They were dropped, so an outlet declared off turned on or
  stayed on.
- **`op_mode = "switch"` in a `unifi_device` `port_override` block now
  returns a port in another mode to normal switching.** It was never sent.
- **A `unifi_device` radio's `ht` of 1, 2, 4 or 8 is now sent.** The provider
  accepted the value and dropped it.
- **`unifi_device` attributes, port and outlet names configured as `""` no
  longer plan a change forever.**
- **Updating a `unifi_port_profile` that names no VLAN setting no longer
  clears the VLAN exclusions made in the UniFi UI.** Every such update
  emptied the list, and the ports then carried every VLAN.
- **Changing a `unifi_port_profile` from storm control levels to rates, or
  back, now sends only the configured kind.** Both were sent, and the apply
  failed with "Provider produced inconsistent result".
- **Removing `lldpmed_notify_enabled`, `name`, `port_security_mac_address`,
  `voice_networkconf_id`, a priority queue level or a storm control
  threshold from a `unifi_port_profile` now clears it.** The apply failed
  with "Provider produced inconsistent result".
- **`unifi_device` no longer crashes the provider over
  `lcm_idle_timeout`.** Setting it crashed, and so did any update of a
  device that reported one. Broken since v0.106.0.
- **Zero and empty values that failed the apply in `unifi_setting` now
  work**: `netflow.engine_id = 0`, `guest_access.expire_number = 0`, a
  `radio_ai` blacklist channel of 0 and `mgmt.ssh_keys = []`.
- **Applying `radius`, `snmp` or `guest_access` secrets no longer fails when
  the controller's answer leaves them out.** State keeps the configured
  value, as a refresh already did.
- **Updating `mgmt.ssh_keys` keeps each key's stored date and fingerprint**,
  which were overwritten with empty strings.
- **Settings the provider does not manage inside `usg.dns_verification`, geo
  IP filtering and SSH key entries are no longer dropped** on write.
- **Importing a `unifi_device` now reads its `port_override` blocks.** They
  came back empty and stayed so, and a port edited in the UniFi UI never
  showed as drift. An imported device now follows every override the
  controller holds until an apply whose configuration covers fewer. If you
  import without declaring the ports, the next plan shows them leaving
  state; applying it changes nothing on the device. Devices already in
  state plan as before.
- **Importing a `unifi_device` now reads its `radio_table`.** It came back
  empty, so the next plan wrote every declared radio again. A radio that is
  not declared plans no change.
- **`min_rssi` and `sens_level` of a `unifi_device` radio no longer fail or
  disappear without their switch.** With `min_rssi_enabled = false` or
  `sens_level_enabled = false` the value is not sent and stays in state as
  configured, where the apply failed. With the switch left out it is now sent.
- **Updating a `unifi_device` sends only the attributes the configuration
  sets.** It also sent the values that state held for the others, such as the
  outlets, the LED settings and the management network, and an empty value for
  those the device does not report. That could undo a change made in the UI
  since the last refresh.
- **The plan after importing a `unifi_device` no longer sets
  `allow_adoption`.** The import gives it its default. The plan still sets
  `forget_on_destroy`, so a destroy straight after an import leaves the device
  adopted, as before.
- **`unifi_device` updates and the `unifi_port` action on one device now take
  turns.** Each reads the device's ports and writes them all back, so two at
  once could undo each other.
- **Removing `port`, `priority`, `ttl` or `weight` from a
  `unifi_dns_record` now removes it from the record.** The apply failed
  with "Provider produced inconsistent result", and every later plan
  tried again.
- **Removing an optional attribute now clears it on the controller** for
  `note` of `unifi_hotspot_op`; `apps` and `cats` of `unifi_dpi_app`;
  `dpiapp_ids` of `unifi_dpi_group`; `server` of `unifi_dynamic_dns`;
  `destination_ips` of `unifi_port_forward`;
  `network_id` of `unifi_radius_user`; `charged_as`, `index`, `trial_reset`
  and the limits of `unifi_hotspot_package`; and the protocol, ICMP type,
  IPsec match, addresses, ports, groups, networks and `src_mac` of
  `unifi_firewall_rule`. The apply failed with "Provider produced
  inconsistent result".
- **A `unifi_hotspot_op`, `unifi_dpi_app`, `unifi_dpi_group`,
  `unifi_firewall_rule`, `unifi_hotspot_package`, `unifi_static_route`,
  `unifi_radius_user` or `unifi_port_profile` attribute configured as `""`, `[]` or `0`
  no longer plans a change forever.** State held null for it.
- **A `unifi_radius_user` with `network_id` can now be created without
  `site`.** The VLAN lookup went to an empty site and the create failed.
- **Changing `network_id` on a `unifi_radius_user` that sets no `vlan` now
  takes the new network's VLAN.** It kept the old one.
- **A server added to a `unifi_radius_profile` without a `port` is no longer
  left out of the update.**
- **A `unifi_radius_profile` server without an `ip`, or a zero
  `interim_update_interval` the controller leaves out, no longer plans a
  change forever.**
- **Removing a list from a `unifi_content_filtering`, or `out_interface`,
  `port` or `type` from a `unifi_nat`, now removes it from the
  controller.** The apply failed with "Provider produced inconsistent
  result".
- **An empty list in a `unifi_content_filtering`, its `schedule`, a
  `unifi_nat` filter, the `destination_ips` of a `unifi_port_forward`,
  the `interfaces` of a `unifi_ospf_router` or the `source`, `destination`
  or `schedule` of a `unifi_firewall_policy` no longer plans a change
  forever.** State held null for it.
- **The `interfaces` of a `unifi_ospf_router` can be added, removed and
  reordered.** Adding or removing one wrote the old list. After a reorder,
  or when an interface was pointed at another network, an interface was
  sent the authentication keys of the one that had its place. The keys now
  follow the network. Removing the whole list, or a metric type, clears it.
- **A `unifi_bgp` can move from `asn`, `router_id` and `peers` to
  `config`.** The configuration rendered from the old attributes was sent
  in place of the written one.
- **`source_limiting` of a `unifi_port_forward` can go back from a firewall
  group to an address.** The apply failed, because the rule still stores
  the group it no longer uses.
- **`in_interface` and `ip_address` of a `unifi_nat` can be changed to
  `""`, and a `MASQUERADE` rule may have an `ip_address`.** Both failed the
  apply. The address of a masquerade rule is kept in state only.
- **An update of a `unifi_nat`, `unifi_power_supervisor` or
  `unifi_firewall_policy` no longer drops settings the provider does not
  know** from inside a filter, the supervisor's timings or a policy's
  source and destination, such as the applications a policy matches.
- **A `unifi_site_to_site_vpn` without a pre-shared key in its
  configuration can be updated, and `pre_shared_key` can be removed from
  the configuration.** Every such update failed. The tunnel keeps the key
  it has.
- **Importing a `unifi_wlan` now reads its passphrase**, so the next plan is
  empty for a configuration that sets `passphrase`. With `passphrase_wo`,
  the first apply after the import takes the passphrase back out of state;
  until then it is there in plain text. An open network imports none.
- **`unifi_setting`'s `ipsec` block can be written.** Every apply answered
  `api.err.Invalid`; the provider now uses the endpoint the web UI does.
- **`unifi_setting` `dashboard.widgets` without `layout_preference` now
  applies.** The controller keeps widgets only under the manual layout, so
  the apply failed with "element 0 has vanished". The provider now sets
  `layout_preference = "manual"` in that case.
- **Importing `unifi_setting` for another site now reads that site.** The
  import recorded the provider's own site whatever ID it was given, so the
  next plan wanted to replace the resource.
- **The documented `name=` import of `unifi_vpn_server` never worked** and
  is gone from the docs. Import a VPN server by ID.
- **A view-only login no longer plans to set every secret again.** The
  controller leaves secret fields out of its answers to such a login, and a
  refresh wrote them to state as empty. A refresh now keeps the value state
  holds; a secret the controller does return is still compared, and an import
  holds none. The controller behaviour was measured on Network 10.6 only.
  A secret removed in the UI may not show as drift, since it can look the
  same as one the controller withheld.
- **A view-only login no longer plans to change `ssh_enabled`,
  `ssh_auth_password_enabled` and `ssh_username` in the `mgmt` settings.**
  Network 11 leaves these out of its answers to such a login too, and they
  read as off and empty.
- **An error page or empty body from the controller or a proxy in front of
  it now reports the HTTP status**, instead of only a JSON parse error or a
  retry count.

## [v0.118.3] - 2026-12-23

### 🔒 Fixed

- **Ports whose `port_override` blocks name different members are written
  in one request.** They were written one group at a time, and a later
  write could put an earlier port's old values back, failing the apply.
- **Declaring `radio_table` on a `unifi_device` whose state holds none,
  as on an imported device, no longer fails** with "Provider produced
  inconsistent result after apply". Thanks to Stephen (GitHub
  `stephenwilley`, #19) for the fix.

## [v0.118.2] - 2026-12-22

### 🔒 Fixed

- **`unifi_device` updates that add, change or remove a `port_override`
  block or `radio_table` entry no longer fail** with "Provider produced
  inconsistent result after apply". The write reached the controller, but
  the returned state kept the previous blocks.

### 🔄 Changed

- **Correction to v0.118.1: it was published only as `oddparts/unifi`.**
  The v0.118.1 entry says it went out under both addresses, but
  `jamesbraid/unifi` did not take it and stops at v0.118.0. Move to
  `oddparts/unifi` as that entry describes to get v0.118.1 or later.

## [v0.118.1] - 2026-12-19

### 🔄 Changed

- **The provider's registry address is now `oddparts/unifi`.** The
  source repository moved to the oddparts organisation, and the provider
  follows it. This release is the same code as v0.118.0, published under
  both `jamesbraid/unifi` and `oddparts/unifi`, so nothing breaks for a
  configuration that still names `jamesbraid/unifi`. Later releases are
  published only as `oddparts/unifi`. Changing `source` alone is not
  enough: OpenTofu still looks up the address the state names, and init
  fails. To move a workspace, in this order:
  1. Back up the state.
  2. Run `tofu state replace-provider -auto-approve
     registry.terraform.io/jamesbraid/unifi
     registry.terraform.io/oddparts/unifi`.
  3. Set `source = "registry.terraform.io/oddparts/unifi"` with
     `version = ">= 0.118.1"`.
  4. Run `tofu init -upgrade`.
  5. `tofu plan` shows no changes.

## [v0.118.0] - 2026-12-18

The provider is now built on go-unifi v1.118.0. That SDK serves UniFi
Network 10.6.109 and 11.1.61, in place of 10.6.109 and 11.0.104, and
carries what it measured on each.

### ⚠️ Breaking Changes

- **`unifi_setting`'s `global_network.default_security_posture` is now
  read-only.** go-unifi measured the controller refusing writes to it
  through this API on UniFi Network 10.6.109 and 11.1.61, even a write of
  the value it already holds (`400 api.err.Invalid`). A configuration that
  set it failed at apply; it now fails at plan, because Terraform refuses
  a value for a read-only attribute. If you set it, remove it from your
  configuration. State needs no change: the attribute keeps showing the
  value the controller holds.
- **`unifi_nat.setting_preference` only takes `auto` or `manual`.**
  go-unifi publishes that constraint again, so any other value fails at
  plan instead of at the controller. A stored empty value now reads back
  as null.

### ✨ Features

- **New resource `unifi_global_config_network`.** It shows the site's
  global network configuration: the gateway's mDNS proxy scope, IGMP
  snooping scope and the default security posture. The controller holds
  one per site and has no create or delete, so creating the resource
  adopts the site's configuration and destroying it leaves the
  configuration as it is. Its id is the site's name, and it is imported
  by the site's name. Every attribute is read-only for now.
  `mdns_enabled_for` is read-only because setting it would also change
  each network's own mDNS setting, `unifi_network.multicast_dns`, and two
  resources writing one value would undo each other on every apply. Set
  mDNS per network with `unifi_network.multicast_dns`; the site-wide
  value shows the result. The other six attributes are read-only until
  go-unifi measures whether the controller takes a written value.
- **`unifi_vpn_client` gains read-only `mss_clamp_ipv6` and
  `wireguard_public_key`.** The controller's own UI sends both for a
  WireGuard client. go-unifi has not measured writing them, so the
  provider shows what the controller holds and never sends them.
- **`unifi_port_profile` gains read-only `dot1x_identity_scope`,
  `dot1x_identity_ulp_user_group_ids` and
  `dot1x_identity_ulp_user_ids`,** the 802.1X identity settings UniFi
  Network 11.1.61 added. `dot1x_ctrl`, on `unifi_port_profile` and on
  `unifi_device`'s `port_override`, now accepts `identity`.
- **`cloud_template.order` is a new read-only attribute** on
  `unifi_content_filtering`, `unifi_dns_record`, `unifi_firewall_policy`,
  `unifi_firewall_zone` and `unifi_traffic_route`, and on the
  `unifi_dns_record` and `unifi_firewall_zone` data sources.

### 🔄 Changed

- **`unifi_port_profile.name` is optional again.** v0.116.0 made it
  required because Network 11.0.104 refused a create without it.
  go-unifi measured 10.6.109 and 11.1.61 accepting such a create, so the
  provider no longer requires it. Without a name the controller calls
  the profile "Unnamed Port Profile". Configurations that set it are
  unaffected.
- **`unifi_firewall_policy` still refuses `source.matching_target =
  "EXTERNAL_SOURCE"` at plan time,** now on go-unifi's measurement
  rather than for lack of one. On UniFi Network 10.6.109 and 11.1.61 the
  create answers HTTP 500 with no id, and the firewall-policy list
  answers HTTP 500 from then on, so every `unifi_firewall_policy` in the
  site would fail to read and the policy cannot be deleted. The error
  now says go-unifi measured the release refusing the value. No release
  lifts the refusal.
- **`unifi_wlan`'s `private_preshared_keys.password` and
  `unifi_vpn_client`'s `wireguard.preshared_key` stay sensitive,** now
  because go-unifi declares them secret rather than by the provider's
  own flag. Nothing changes in plans or state.
- **Fields UniFi Network 11.1.61 added that are not yet attributes:** the
  network fields `lte_lan_enabled_devices`, `tagged_networkconf_ids` and
  `wan_vlan_networkconf_id`; `unifi_device`'s `usb_enabled` and
  `usb_over_ip_client_mac` and its port overrides' 802.1X identity
  settings; `unifi_firewall_policy`'s `source.web_domains`,
  `source.web_group_id` and `source.web_matching_type`; 27 guest access
  settings and one global switch setting on `unifi_setting`; and five
  client attributes on the client data sources.

## [v0.117.1] - 2026-12-13

### 🔒 Fixed

- **`unifi_dns_record.port` and `unifi_nat.rule_index` are range-checked
  at plan time.** The bounds come from the ranges go-unifi measured on
  UniFi Network 10.6.109 and 11.0.104: `port` takes 0 to 65535 and
  `rule_index` 0 to 2147483647. A value outside them now fails at plan
  instead of at apply. `port` lost its check in v0.117.0, when go-unifi
  started publishing the bound as a measured range instead of a pattern.
  `rule_index` never had one. go-unifi also measures ranges for `unifi_nat`'s
  `port`, `source_filter.port` and `destination_filter.port` and
  `unifi_firewall_policy`'s `source.port` and `destination.port`, but
  those are strings that can hold a list or span such as `80,443` or
  `8000-8010`, so they get no numeric bound.

## [v0.117.0] - 2026-12-13

The provider is now built on go-unifi v1.117.0, which corrects
several field types to what the controller stores and sends, and drops
fields the controller doesn't store.

### ⚠️ Breaking Changes

- **`unifi_nat`'s `port`, `source_filter.port` and
  `destination_filter.port` are now strings.** The controller stores and
  sends these ports as strings, so go-unifi now types them that way.
  Write them quoted (`port = "8080"`). Terraform still converts an
  unquoted number, but anything that reads the attribute now gets a
  string. Existing state upgrades on its own: a stored number becomes its
  decimal string, and a null stays null.
- **`unifi_ospf_router`'s `interfaces[].cost`, `dead_interval`,
  `hello_interval` and `priority` are now numbers.** The controller stores
  and sends them as integers. Write them unquoted (`cost = 10`). Terraform
  still converts a quoted integer, but anything that reads the attribute
  now gets a number. Existing state upgrades on its own: a stored string
  holding a base-10 integer becomes that number, and an empty, null or
  non-integer string becomes null, so the next plan shows the configured
  value against null instead of the upgrade failing. A `priority` of `0`
  reads back as `0`; an unset member reads back as null.
- **`unifi_firewall_policy`'s `destination.client_macs`,
  `destination.match_mac` and `source.web_domains` are removed.** go-unifi
  measured that the controller doesn't store them on that side of a
  policy, so setting them had no effect. Delete them from your
  configuration. Existing state upgrades on its own and drops them.
  `source.client_macs`, `source.match_mac` and `destination.web_domains`
  are unchanged.
- **Validators follow go-unifi v1.117's published constraints.** New ones
  reject values the controller refuses: `unifi_content_filtering`'s
  `categories`, `safe_search` and `schedule.mode`, and
  `unifi_ospf_router`'s `redistribute_connected_routes_metric_type` and
  `redistribute_static_routes_metric_type` (`e1` or `e2`). Constraints
  go-unifi no longer publishes are gone, so these now leave the check to
  the controller: `unifi_dns_record`'s `name` and `value` lengths,
  `unifi_bgp`'s `description` and `uploaded_file_name` lengths,
  `unifi_traffic_route.description`'s length, `unifi_nat`'s `protocol`
  and `setting_preference`, and `unifi_firewall_policy`'s `protocol` and
  the endpoints' `matching_target`, `matching_target_type` and
  `port_matching_type`. `unifi_dns_record`'s `port` range check is gone
  too: go-unifi now publishes it as a measured range (0 to 65535), which
  the provider doesn't yet turn into a validator.
- **`unifi_firewall_policy` refuses `source.matching_target =
  "EXTERNAL_SOURCE"` at plan time.** On UniFi Network 10.6.109 and
  11.0.104, creating such a policy answers HTTP 500 with no id, and the
  controller's firewall-policy list then answers HTTP 500 until the policy
  is removed outside Terraform. Whether removing it restores the list has
  not been measured. The provider reads every policy through that list,
  so one such policy would fail every `unifi_firewall_policy` in the site.
  The refusal applies on every release, including ones go-unifi hasn't
  measured, and lifts on its own once go-unifi records a release accepting
  the value.

### ✨ Features

- **The fields go-unifi v1.117 added are now attributes.** An attribute
  you can set is one go-unifi measured the controller taking a written
  value for, and reading it back, on both UniFi Network 10.6.109 and
  11.0.104. Every other new
  attribute is read-only until go-unifi measures it: it shows what the
  controller holds, its description says it is read-only, and the
  provider never sends it.
  - `unifi_wireguard_peer`: settable, sensitive `preshared_key`. A write
    that leaves it out keeps the key the peer has. Read-only
    `interface_ipv6`, `ulp_user_id` and `legacy_id`.
  - `unifi_firewall_policy`: settable `match_ip_sec_type` and
    `destination.web_matching_type`. Read-only `hits`, `last_hit`,
    `origin_id`, `origin_type`, `cloud_template`, `source.mac`, `source.macs`,
    `source.mac_group_id`, `source.regions`, `source.radius_user_ids`,
    `source.ulp_user_ids`, `source.ulp_user_group_ids`,
    `source.wireguard_user_ids`, `source.iid`,
    `source.match_opposite_iid`, `destination.regions`,
    `destination.web_group_id`, `destination.iid` and
    `destination.match_opposite_iid`.
  - `unifi_ospf_router`: settable `redistribute_bgp_routes_metric_type`.
    Read-only `device_mac`, and sensitive `interfaces[].md5_authentication_keys`
    and `interfaces[].plain_text_authentication_key`.
  - `unifi_traffic_route`: read-only `hidden_id`, `origin_id`,
    `origin_type`, `predefined` and `cloud_template`.
  - `unifi_content_filtering`: settable `schedule.repeat_on_days`.
    Read-only `schedule.date`, `schedule.date_start`, `schedule.date_end`,
    `schedule.time_all_day`, `schedule.time_range_start`,
    `schedule.time_range_end` and `cloud_template`.
  - `unifi_nat`: read-only `source_filter.address_matching_type` and
    `destination_filter.address_matching_type`. go-unifi measured them on
    11.0.104 only.
  - `unifi_bgp`: read-only `device_mac`, `error`, `last_error`,
    `redistribute_to_sd_wan` and `redistribute_to_sd_wan_type`.
  - `unifi_dns_record` and `unifi_firewall_zone`: read-only
    `cloud_template`.
  - `unifi_ap_group`: read-only `external_id`.

  `origin_type` is read-only on both resources although the controller
  accepts a written value: go-unifi measured every accepted spelling
  reading back empty, so a configured value would plan one thing and
  apply null.
- **The client data sources serve 31 more client attributes.**
  `unifi_client_info`, `unifi_client_info_list` and `unifi_client_list`
  now return the 802.1X identity (`dot1x_identity`), assigned user,
  RSSI averages, roaming and uplink details, Wi-Fi multi-link details
  (`mlo_details`), Matter device details, the UPS a client draws from,
  and more. `unifi_ap_group`'s data source adds `external_id`, and
  `unifi_dns_record`'s and `unifi_firewall_zone`'s add `cloud_template`.

### 🔒 Fixed

- **Updates no longer clear nested settings the provider didn't model.**
  An object written whole on every update (an OSPF interface, a NAT
  filter, a firewall policy's source or destination, a content filtering
  schedule) sent any member the provider didn't model as empty. MD5 and
  plain-text OSPF authentication keys, a content filtering date range or
  time window, and a firewall policy's MAC group or region match set in
  the controller's UI were cleared on the next apply, and
  `source.match_opposite_iid`, `destination.match_opposite_iid` and
  `schedule.time_all_day` were forced to false. Those members are now
  attributes, and a write sends back the value the controller holds.
  An OSPF interface takes its keys from the stored interface serving the
  same `network_id`, so reordering `interfaces` keeps each interface's
  keys, and an interface for a new network carries none. Those keys show
  as "(known after apply)" in a plan that changes the router.

## [v0.116.1] - 2026-12-02

### 🔒 Fixed

- **Updating a resource no longer fails when the controller fills a value
  that state held empty.** An Optional and Computed attribute left out of
  the configuration was planned as the stored value, including a stored
  null. When the controller set that attribute on write, Terraform rejected
  the apply as an inconsistent result. On Network 11.0.104, updating a
  `unifi_wan` without `ipv6_setting_preference` failed with "was null, but
  now cty.StringVal("manual")". Such an attribute now keeps only a non-null
  stored value. A null one plans as "(known after apply)" and takes the
  controller's value. This covers 314 attributes across 37 resources. A
  resource with no configured change still plans no changes, including one
  whose unset nested attribute, such as `unifi_network`'s
  `dhcp_v6_server`, holds a value the controller filled.

## [v0.116.0] - 2026-11-30

v0.115.0 and v0.114.1 were tagged but never published to the registry,
so their changes reach the registry with this release. v0.115.0's entries
are folded in below. v0.114.1 keeps its own section. Read it too if you
are upgrading from v0.114.0 or earlier.

The provider now supports UniFi Network 11. Network 11 (11.0.83 and later)
moves the controller to PostgreSQL and gives every object a new UUID id.
Upgrading a controller in place therefore changes the id of everything
already in state. This release carries state across that change. It was
tested on UniFi OS Server 6.0.21 by building state on Network 10.6.109,
upgrading the console in place to 11.0.104, and checking each resource's
new id against the migration's own old-to-new table.

The provider is now built on a go-unifi that serves two controller
releases, UniFi Network 10.6.109 and 11.0.104, and carries what each was
measured to do. Where the releases disagree about what a create needs, the
schema takes the stricter answer, so one configuration validates against
both.

### ⚠️ Breaking Changes

- **Removing an attribute from a configuration no longer resets it to the
  schema default.** Defaults now apply only when a resource is created.
  Previously they applied whenever an optional attribute was left out,
  including on import and update. Importing an object whose stored value
  differed from a default, or deleting an attribute's line, planned a write
  back to the default. The provider now keeps the value the controller
  holds. To change a value, set it explicitly instead of deleting the line.
  New resources get exactly the values they got before. This covers 181
  attributes across 30 resources. Provider-only flags (`allow_adoption`,
  `forget_on_destroy`, `allow_existing`, `skip_forget_on_destroy`) keep
  their defaults.
- **`unifi_port_profile.dot1x_idle_timeout` no longer defaults to `5m0s`.**
  When the configuration leaves it out, a new profile gets the
  controller's own value, and an existing or imported profile keeps
  whatever it holds. Previously, adopting a profile that had no idle
  timeout wrote 300 seconds to it on the first apply.
- **On Network 11, refresh stops with an error rather than dropping a
  resource whose old id no longer resolves.** Previously a resource whose
  id returned 404 was removed from state, and the next apply re-created
  it, leaving two copies of an object that still existed under its new
  id. The error's summary is `Stale Pre-Network-11 ID`. Its message names
  the resource type, id and site, and gives both ways out: `state rm` and
  re-import with the new id, or `state rm` alone if the object really was
  deleted. Most resource types now re-home on their own (see below), so
  this appears only for the ones that can't, chiefly firewall policies.
- **A create the controller accepts but does not store is now an error.**
  On Network 11, creating a classic firewall rule, DPI app or DPI group
  succeeds with no id and stores nothing. These collections give way to
  firewall policies on a zone-based site. The apply used to report
  success for an object that did not exist.
- **On Network 11, changing a network's purpose away from `guest` while it
  sits in the hotspot zone is a plan-time error** asking for
  `firewall_zone_id`. Network 11 decides a network's purpose by its zone,
  so the change would never take effect and the plan would never settle.
- **`unifi_port_profile.name` is now required.** Network 11.0.104 refuses
  to create a port profile without a name. A configuration that left it
  out could not create a profile on 11 before either. Now it fails at
  plan time on every release.
- **`unifi_setting.guest_access.auth_url` rejects control characters.**
  Network 11.0.104's definition constrains the field to
  `^[^\x00-\x1F\x7F]*$`. 10.6.109 had no pattern for it.
- **`unifi_firewall_rule`, `unifi_dpi_app`, `unifi_dpi_group` and
  `unifi_wlan_group` fail at plan time on Network 11.** Network 11.0.104
  no longer serves these object types. Before, a create failed at apply
  with no clear reason. Now the plan stops with an error that names the
  replacement: `unifi_firewall_policy` for firewall rules, and
  `unifi_ap_group` with `unifi_wlan.ap_group_ids` for WLAN groups. The
  DPI types have no replacement in this provider. On 11, a refresh drops
  state left over from 10.x with a warning and sends the controller
  nothing, so removing the resource from configuration plans cleanly.
  Import and list fail with the same error. Nothing changes on 10.x.

### ✨ Features

- **State carries across a Network 11 upgrade.** On refresh each resource
  moves to its new id at the same address. The id and the resource
  identity both change, so `resource_drift` in `tofu show -json` maps
  each old id to its new one. Run `apply -refresh-only` to record the
  move. How each type finds its object:
  - networks, WLANs, port profiles, client groups and WireGuard servers:
    the controller still answers a read by the old id, under the new one.
  - devices by MAC, firewall zones and AP groups by name, DNS records by
    key and record type, power supervisors by client MAC, and sites by
    their short name. If two objects match, refresh fails instead of
    guessing.
  - WireGuard peers by public key, within their re-homed server. The name
    is used only when no key is stored.
  - clients keep their network reference, which the migration rewrites.

  Firewall policies are not re-homed. Their smallest unique key includes
  zone ids that move in the same refresh, so they stop at the
  `Stale Pre-Network-11 ID` error and need a re-import. Importing one
  plans no changes.
- **Imports accept a Network 11 UUID as an id.** Previously a UUID import
  handle was taken as a name on the resources that also import by name
  (zone, network, site, WAN and WLAN), and the lookup failed.
- **A guest network on Network 11 is planned into the hotspot zone** when
  `firewall_zone_id` is not set. Network 11 stores a guest network sent
  with no zone as a corporate network in the Internal zone, so it never
  matched its configuration.
- **`unifi_setting.igmp_snooping` carries the querier and flood
  settings.** The section modelled only `enabled` and `network_ids`, so a
  controller with a querier set in UniFi Network, such as
  `failover_querier`, showed drift the provider could not capture. It now
  also has `querier_mode`, `primary_querier`, `failover_querier`,
  `querier_subscription_mode`, `querier_switches`, `querier_addresses`,
  `subscription_mode`, `switches`, `fastleave_for_network_ids`,
  `flood_known_protocols`, `flood_unknown_multicast_for_network_ids`,
  `forward_unknown_mcast_router_ports` and
  `auto_unknown_traffic_handling`. An attribute left out of the
  configuration is read from the controller and never sent, so existing
  configurations plan no change and keep what the UI set. Network 11
  refuses to enable snooping while `querier_mode` is
  `PRIMARY_AND_FAILOVER`, its default, with no primary querier. On 11
  that is now a plan-time error that says to set `primary_querier` or
  `querier_mode = "OFF"`. An attribute left out of the configuration is
  judged by the value the controller holds, or by the factory default
  when there is no state yet. 10.6 accepts the write and plans as
  before.

These values come from the Network 11.0.104 definitions. Network 10.6.109
does not define them and refuses them on apply.

- `unifi_wan.type` and the `unifi_network` data source's `wan_type`
  accept `ipip,asahi`, `ipip,jpix`, `ipip,multifeed` and `ipip,ntt`.
- The `unifi_network` data source's `wan_netmask` accepts
  `255.255.255.255`.
- `unifi_vpn_server.openvpn.encryption_cipher` accepts `AES_192_CBC` and
  `AES_128_CBC`.
- `unifi_device.radio_table`: `radio` accepts `ah`, `ht` accepts `1`, `2`,
  `4` and `8`, and `channel` accepts 15, 18, 19, 22-24, 26-28, 30-32,
  35, 39, 43, 47, 50, 51, 55 and 59.

### 🔄 Changed

- **Destroying a `unifi_wan` no longer deletes a WAN it did not create.**
  Creating a `unifi_wan` in a group that already has a WAN, such as the
  site's own "Internet 1" in the default `WAN` group, takes that WAN over.
  Destroy used to delete it whenever the controller allowed it, taking
  down an uplink Terraform never created. The provider now records at
  create time whether it adopted the WAN or created it. Destroying an
  adopted or imported WAN removes it from state, leaves it on the
  controller and warns `WAN Released, Not Deleted`, naming the WAN and its
  id. A WAN the provider created is still deleted. State written by an
  earlier provider version carries no record, so those WANs are released
  too. To delete a released WAN, remove it in UniFi Network after the
  destroy.
- **`unifi_nat.rule_index` can be set, and a rule created without one
  gets the lowest free index on its site.** The controller counts a
  missing index as a value and never assigns one, so on any site already
  holding an index-less NAT rule, such as one migrated to Network 11,
  every create without `rule_index` failed as a duplicate. The provider
  now lists the site's rules and sends the lowest index in the range
  go-unifi measured (0 to 2147483647 on 10.6.109 and 11.0.104). Rules
  already on the controller are not renumbered. An index the provider
  picks can still collide with a `rule_index` set on another rule in the
  same plan that has not been created yet, so set it on every rule to
  avoid that. When the controller refuses a duplicate, the error names
  the index the provider sent.
- **On Network 11, a WAN created without `load_balance.type` is sent as
  `failover-only`, because 11 requires a type.** Network 11.0.104 refuses
  a WAN create that carries no type and has no default of its own, so
  such a `unifi_wan` failed at apply. `failover-only` is the provider's
  choice. It is stored with no weight and does not change how traffic is
  distributed. A type set in configuration is sent as written, and
  nothing changes on 10.6, which accepts the omission. Adopting an
  existing WAN leaves its type alone.

### 🔒 Fixed

- **`unifi_device` imports by MAC again.** Since 0.114.0 a MAC import id
  failed with "Import ID must be in format 'site:id' or 'id'". The device
  resource accepts a MAC, colon- or dash-separated or bare hex,
  optionally prefixed `site:`, as 0.101.2 did. On Network 11 the MAC is a
  device's only stable handle.
- **Imported networks no longer warn about values that will not reach the
  controller.** A configuration generated with `-generate-config-out`
  raised eight "Value will not reach the controller" warnings for DHCP
  attributes it left null.
- **Updates to v2 objects no longer clear fields the provider does not
  model.** A v2 write replaces the stored object, and go-unifi's masked
  update used to send only the named fields. It now reads the stored
  object, overlays the changes and writes the whole object back. This
  covers firewall policies, zones, DNS records, AP groups, traffic routes,
  NAT, content filtering and OSPF routers.
- **`unifi_hotspot_package` creates on Network 11.** The controller
  returns some numeric fields, such as `trial_reset`, as quoted strings,
  so the create failed to decode the controller's own reply after the
  package had already been created.
- **An imported port profile with no `autoneg` stored no longer reads as
  `autoneg = false`** (#97). Port profiles stored on Network 10.6 can lack
  the key, and the provider recorded it as false in state and in
  configuration generated by `-generate-config-out`. The Network 11
  migration writes `"autoneg": true` into such a profile, so the next plan
  turned autonegotiation off on every port using it. The provider now
  reads a missing key as null and keeps it off the wire.
- **`unifi_client.groups` no longer plans a reorder after every refresh on
  Network 11.** Network 11 returns a client's network-members groups in
  its own order rather than the order written, so a client with two or
  more groups never reached an empty plan. When the controller reports the
  same groups, the provider now keeps the order from configuration. A
  change in membership still shows up as drift.
- **Updating an OpenVPN `unifi_vpn_server` no longer fails with
  "inconsistent values for sensitive attribute" on Network 11.** When
  state held no value for one of the controller-issued keys or
  certificates, the plan promised it would stay empty, and the update
  failed once the controller returned it. The plan now leaves such a
  member unknown, so the controller's value is accepted. A key already in
  state is kept as before.
- **A `unifi_dhcp_option` whose code the controller returns as a number
  no longer fails to create or read.** The SDK decoded `code` only as a
  JSON string, so a reply carrying `"code": 100` failed with "cannot
  unmarshal number". It now accepts either form.
- **A `unifi_setting.locale` write refused by a UniFi OS console now says
  why.** Inside UniFi OS the console owns the timezone, and the
  controller refuses the write with a bare `api.err.NoEdit` on 10.6 and
  11 alike. The error now reads "this console manages locale; set it in
  UniFi OS settings", followed by the controller's code. A standalone
  controller stores the write as before.
- go-unifi is resolved at v1.116.0.

### ⚠️ Known Issues

- **`unifi_site_to_site_vpn` with `dynamic_routing = true` on Network 11
  needs a site-owned `local_ip`, and acceptance tests don't exercise it
  yet.** Network 11 refuses a dynamic-routing tunnel without a local IP
  the site owns, such as a static WAN's address. The test fixture can't
  provide a static WAN, because `unifi_wan` refuses `type = "static"`, so
  the dynamic-routing tests run only on 10.6.
- **Six `unifi_setting` settings are not exercised by acceptance tests:**
  `ipsec`, `global_network`, `doh.custom_servers`, the `ips` honeypot,
  `auto_speedtest` and the `dashboard` widgets. The first five need a
  real controller, UDM-class hardware for the honeypot and a WAN uplink
  for the speed test. Dashboard widgets do not survive a second write on
  the emulated controller the tests run against.

## [v0.114.1] - 2026-10-26

### 🔒 Fixed

- **State written by 0.101.2 plans again.** Upgrading from 0.101.2 to
  0.114.0 failed every plan in two ways:
  - every `unifi_client` failed with `attribute "id" is required` and no
    resource address. 0.101.2 stored a client's identity as `mac` alone,
    and a later release added `id` without raising the identity schema
    version, so OpenTofu could not decode the stored identity.
    (Terraform 1.16 decoded it, then failed with `Unexpected Identity
    Change` instead.) The client identity schema is now version 1, and
    the upgrade carries `mac` over and leaves `id` null.
  - an imported `unifi_dynamic_dns` failed with `Unexpected Identity
    Change`, because 0.101.2 stored its identity's `site` as null and a
    refresh now filled in the default site.

  Refresh now returns a stored identity unchanged on every resource, and
  writes one only when none was stored. An acceptance test creates state
  with 0.101.2, then plans it with the current build and expects no
  errors, no changes and the same identities.

## [v0.114.0] - 2026-09-18

### ✨ Features

- **Six new resources**, each derived from the controller's own
  definitions and proven against a live controller:
  - `unifi_wlan_group` — WLAN groups.
  - `unifi_dhcp_option` — custom DHCP options.
  - `unifi_dpi_app` and `unifi_dpi_group` — deep-packet-inspection
    application rules and groups.
  - `unifi_hotspot_op` — hotspot operators.
  - `unifi_schedule_task` — scheduled device firmware upgrades.
- **Four new `unifi_setting` sections**: `usw` (switch settings), `global_ap`
  (AP radio defaults), `connectivity`, and `device_supervision`.

### 🔒 Fixed

- **`unifi_firewall_rule` no longer accepts a `rule_index` in
  `3000-3999`, which the controller has always refused.** The validator
  advertised a `3000-3999` WAN block and the shipped examples used
  `3001`/`3002`, but no controller version accepts a 3xxx index -- checked
  on 10.4.57, 10.5.67 and 10.6.101, each returns HTTP 400. The
  `2000`/`3000`/`4000` per-interface split is a UI convention the API does
  not enforce: every ruleset takes a `2000-2999` or `4000-4999` index
  (or the high ranges `20000-29999`/`40000-49999`). The validator now
  allows only those ranges, the examples use valid indexes, and the
  description drops the bucketing claim. Configs copied from the old
  examples failed at apply on every version; they now fail at plan
  instead, and the examples work.

- **The WAN interface fields now accept `wan3` through `wan9`.**
  `unifi_dynamic_dns` and `unifi_port_forward` capped their WAN selector
  at `wan2`, refusing the higher interfaces the controller declares
  (`wan[2-9]`). The provider now derives the validator from the
  controller's own pattern, so it accepts exactly what the controller
  does; `unifi_port_forward` additionally accepts `all` on its
  per-destination interface, which the controller allows.

- **The remaining resources that could print credentials in an error now
  strip the request body too.** v0.109.0 covered resources built on the
  shared resource kit. The rest call the controller API directly and
  passed the error through untouched, so a failed apply could still
  disclose whatever the SDK's own redaction missed. `unifi_dynamic_dns`
  is the clearest case: it writes a `password`, and that value stayed
  hidden only because the SDK's redaction list happens to contain the
  substring `password`. The controller declares 64 sensitive fields;
  that list matches 13 of them. All 85 places where the provider turns a
  controller error into a Terraform message now drop the request body,
  and a test fails the build if a new one is added without it.

- **`unifi_device` now reflects the controller's real state for every
  declared `port_override` attribute.** On refresh it reconciles every
  attribute a block declares (previously only six of about forty-four),
  so out-of-band drift on any of them is seen instead of silently kept.
  `op_mode` is read back from the controller, so a port the controller
  holds in aggregate or mirror mode is no longer reported as `switch`.
  And a declared attribute is no longer overwritten by the prior plan on
  apply, so these reconciled reads survive rather than being undone.

### ✨ Features

- **New resource `unifi_ospf_router`** manages OSPF routers: the router
  ID, its areas and the networks announced into them, per-interface
  cost/interval/priority settings, and redistribution of BGP, connected
  and static routes. Derived from the pinned controller's own
  `OSPFRouter` definition. The controller requires a `router_id` and at
  least one area on every router.
- **New resource `unifi_nat`** manages source NAT rules: the rule type,
  protocol, source and destination filters, and the outbound interface.
  Derived from the controller's own `Nat` definition. The controller
  requires a protocol and both filters on every rule, and rejects a
  cleared `in_interface` or `ip_address` on update — drop the attribute
  rather than blanking it.
- **New resource `unifi_content_filtering`** manages content-filtering
  rules: the categories to block, a name, an optional schedule, and the
  networks or clients the rule applies to. Derived from the controller's
  own `ContentFiltering` definition. The controller requires `categories`,
  `name` and `schedule` on create, and refuses a rule that names neither a
  network nor a client.
- **New resource `unifi_hotspot_package`** manages a guest-portal hotspot
  package: the trial duration, rate and quota limits, and which payment
  fields the guest-portal payment form collects. Derived from the
  controller's own `HotspotPackage` definition. The controller requires
  `trial_duration_minutes` on every create and refuses a masked update
  that omits it, even one touching only an unrelated field — this
  resource always sends it. Only the free-trial packages that fact
  describes are modeled; a paid, hourly package needs
  `trial_duration_minutes` absent, which this resource cannot express
  yet.

### 🔧 Maintenance

- The bundled go-unifi client is now v1.114.0 (17 documented breaking
  Go API changes from v1.113.0; the provider pins by commit and builds
  against all of them). Its error messages no
  longer include the request body at all (previously appended to every
  failed request's error, redacted by field-name guesswork), and when a
  caller opts back in, redaction is derived from the controller's own
  list of sensitive fields instead of six substrings.

- The check that finds tests which cannot fail no longer accepts
  `err.Error()` as an assertion. It matched any method call named
  `Error`, so a test that asserted nothing passed as long as some
  function it called formatted an error. Three `unifi_device` schema
  tests had been passing that way since they were written.

- Several plan-time validators the provider had transcribed by hand are
  now derived from the controller's constraint table instead. The
  hand-copied `unifi_firewall_policy.connection_states` value list is
  dropped for the derived one (same values), and the derived
  `unifi_dns_record` record types and firewall ICMP type names are
  re-measured against the current controller: `unifi_dns_record` no
  longer offers `PTR` or `SOA`, which this controller rejects.

### ✨ Features

- **Plan-time validation is now derived from the controller's own rules.**
  Numeric ranges, value lists, length limits and list-element patterns
  that were hand-copied into the provider now come straight from the
  bundled controller schema, and 43 attributes that had no check at all
  gain one — values the controller has always rejected (an out-of-range
  `radio_table.antenna_gain`, a typo in `setting.ips.enabled_categories`,
  a malformed MAC in `wlan.mac_filter.list`) now fail at plan instead of
  at apply. Five hand-copied ranges turned out to disagree with the
  controller and are corrected: `unifi_dns_record.port` accepts the full
  1–99999 the controller does (it was capped at 65535),
  `unifi_network.vlan` is 2–4018 (was 1–4094), and `unifi_wan` no longer
  accepts `egress_qos.priority = 0`, `load_balance.weight = 100` or
  `load_balance.failover_priority = 10`, none of which the controller
  ever accepted.

## [v0.109.0] - 2026-08-31

### ⚠️ Breaking Changes

- **`unifi_device`: a `port_override` block now writes only the attributes
  it names, not the whole port array.** Previously any change to a
  device's `port_override` blocks re-sent the entire port-override array
  on every apply. A declared port's entry was rebuilt from this
  provider's own model, so any attribute the block left unset reverted
  to its default, and any controller-side field this provider doesn't
  model (e.g. `eee_enabled`) was cleared outright — a port with no block
  at all was unaffected, since its entry passed through unchanged. Each
  apply now issues one write per distinct set of declared attributes,
  naming only those attributes, so a member a block doesn't set, a port
  with no block, and unmodeled controller fields all keep their current
  value. A `port_override` block that names no attribute besides `index`
  is now a no-op ("manage this port, change nothing") rather than an
  incomplete write.
- **Removing an attribute from a `port_override` block no longer clears
  it on the controller.** The old whole-array write cleared a removed
  attribute as a side effect of resending the array without it; the new
  write simply stops mentioning it, and the controller keeps whatever it
  last held. To clear a value, set it explicitly instead of deleting the
  line. `op_mode` is the sharpest case: setting it back to `"switch"`
  (the default) has no effect on the wire, because the default is never
  written — remove a link aggregation on the controller directly instead.
- **An apply touching ports with different declared attributes now
  issues one API call per distinct set of attributes, not one call for
  the whole array.** This is what makes the two changes above safe; a
  config declaring many differently-shaped `port_override` blocks now
  issues more requests per apply than before.

- **`unifi_network.domain_name` now rejects dotted names whose final label
  is not 2 to 63 ASCII letters.** The attribute never carried a derived
  validator before: the controller's own pattern uses lookahead, which Go's
  regular expression engine cannot compile, so the provider suppressed it.
  This release compiles the controller's patterns with an engine that
  handles them, so the rule reaches plan time for the first time. Names such
  as `internal.corp1`, `domain.local2`, `net.1`, `a.b` and `192.168.1.1` are
  now refused. None of them ever worked — the controller rejected them at
  apply, re-measured against a live controller for this release — so what
  changes is when the failure arrives, not whether it does. A single
  undotted label still works, so `corp1` is accepted where `internal.corp1`
  is not. Note that the controller's pattern refuses every punycode top
  level domain, so an internationalised domain cannot be set here at all.
- **Five `unifi_setting` attributes gain validation they never had.** The
  code generator had never derived validators for the top-level fields of
  any settings section, because the controller's constraint table is keyed
  differently from its Go types and the lookup silently found nothing.
  Fixed here. Nineteen sets that had been transcribed by hand turn out to
  have been transcribed correctly and are unchanged. Five fields had no
  validator at all and now do: `mgmt.ssh_password` (1 to 128 characters and
  no newline, so an empty value is refused), `mgmt.ssh_username` (a
  Unix-style name), `usg.mss_clamp` (`auto`, `custom`, `disabled`),
  `usg.timeout_setting_preference` (`auto`, `reduced`, `manual`), and
  `usg.upnp_wan_interface` (`WAN`, or `WAN2` through `WAN9` — there is no
  `WAN1`).
- **`unifi_firewall_policy.protocol` no longer accepts malformed values such
  as `axX25` or `ax:25`.** The controller's constraint table spelled the
  AX.25 protocol with an unescaped dot, so the derived validator read it as
  "any character" and accepted anything of that shape. Values naming the
  real `ax.25` protocol are unaffected. This does not apply to
  `unifi_firewall_rule.protocol`, which continues to accept those values —
  measured on the same controller, the newer firewall-policy endpoint
  refuses them while the older firewall-rule endpoint accepts and stores
  them. The two attributes differ because the two controller surfaces do.

### 🔒 Fixed

- **Credentials no longer appear in Terraform error messages.** When the
  controller rejected a write, the provider included the request body in the
  resulting error. Values were redacted only if the field's name contained
  one of six substrings, so anything named differently was printed in full.
  Affected fields included OpenVPN CA, server, Diffie-Hellman and shared
  client private keys, and the guest portal's payment gateway credentials.
  Any failed apply could disclose them — into a terminal, a CI log, or a bug
  report. The provider now strips the request body from errors raised by
  resources built on the shared resource kit, which is most of them.
  Resources that call the controller API directly were not covered; see
  v0.110.0.

### ✨ Features

- **`unifi_setting` gains sixteen new sections**: `locale`, `global_nat`,
  `ssl_inspection`, `ipsec`, `dashboard`, `ether_lighting`,
  `global_network`, `traffic_flow`, `mdns`, `teleport`,
  `magic_site_to_site_vpn`, `global_switch`, `netflow`, `radio_ai`, `snmp`
  and `guest_access`, each derived from the pinned controller's own
  definitions.
- **`guest_access` covers the guest portal** — authentication mode, session
  expiry, RADIUS and voucher access, payment gateways, social login, network
  scoping and the portal's appearance — managing 90 of the 92 settings the
  controller defines. The two it does not, `allowed_subnet_` and
  `restricted_subnet_`, are refused by this controller generation on every
  write.
- Two sections are readable but not writable on this controller generation:
  `ipsec` and `global_network` refuse every write with `api.err.Invalid`.
  They are exposed so their values can be read.

### ⚠️ Known Issues

- **Stored credentials are readable back through the API.** On this
  controller generation, every `x_`-prefixed secret in `guest_access`,
  `radius` and `snmp` is returned in full when read, so anyone with read
  access to the settings API can retrieve payment gateway keys, RADIUS
  secrets and SNMP community strings. This is the controller's behaviour and
  is unchanged by this release, but the release exposes eighteen more such
  fields than before.
- **Four `unifi_network` DHCP attributes are silently discarded when
  `setting_preference` is `"auto"`.** `dhcp_server.wins.enabled`,
  `dhcp_server.ntp_enabled`, `dhcp_server.dns_enabled` and
  `dhcp_server.unifi_controller` apply cleanly, are recorded in state as
  written, and are dropped by the controller. Set `setting_preference =
  "manual"` to have them stick. A WINS address is stored while its enable
  flag reverts, so the address looks configured but is switched off. This
  has been true since the controller lock in v0.106.0 and is documented here
  for the first time.
- **`guest_access.auth_url` is silently discarded unless `auth` is
  `custom`**, and setting `auth = custom` requires `custom_ip`.
- **`dashboard.widgets` is accepted on the first write to the section and
  silently discarded on every write after**, on this controller generation.

### 🔧 Maintenance

- Controller validation patterns are now executed by an engine that
  understands the dialect they were written in, rather than Go's own. Across
  the 583 patterns both engines can compile there are zero behavioural
  differences. The gain is the four patterns Go could never compile at all.
- A golden corpus records what each of the controller's 723 constraint
  patterns accepts and rejects, so a future dependency bump reports which
  values changed meaning rather than only that a pattern's text moved.
- `unifi_setting.radius.secret` accepts slightly more than before: its old
  length check counted bytes and its derived replacement counts characters,
  so a secret under 48 characters but over 48 bytes is now accepted.
- The acceptance harness names the controller image it starts and fails the
  run if the controller that boots reports a different version than the one
  pinned.
- go-unifi is pinned to v1.111.0.

### 📖 Documentation

- **`unifi_device`: `port_override.tagged_networkconf_ids` and
  `mgmt_network_id` now say what this controller generation actually
  does with them.** A live-controller measurement found that setting
  `tagged_networkconf_ids` is accepted (`200`/`rc:ok`) and then
  discarded, with `forward` additionally reverted to `"all"` — the
  value never takes effect. Setting it now also produces a plan-time
  warning naming the attribute. It stays a warning, not an error,
  since a different or future controller generation may honor it.
  `mgmt_network_id`'s own description told practitioners to tag the
  VLAN on the uplink with a `tagged_networkconf_ids` entry before
  setting `mgmt_network_id` — advice that, given the above, tags
  nothing, so the following `mgmt_network_id` apply could still drop
  the device's management path. It now says to tag the VLAN through
  the controller's own UI instead, until a provider path that works is
  found. The device side of this — whether an adopted device would
  apply a tag the controller did accept — remains unmeasured; nothing
  here claims otherwise.

## [v0.108.0] - 2026-08-29

### ⚠️ Breaking Changes

- **Twelve `unifi_setting` attributes across six sections now read back a
  plain empty value instead of `null` once their section is managed and
  the controller reports the field empty; one reads back `null` where it
  used to read a value.** The resource kit's masked-write path applies a
  single schema-driven rule for every section, in place of each section's
  own hand-written mapper: `auto_speedtest.cron_expr`, `syslog.ip`,
  `syslog.netconsole_host`, `usg.mss_clamp`,
  `usg.timeout_setting_preference`, `usg.upnp_wan_interface` and
  `usg.geo_ip_filtering_countries` now read `""` instead of `null`;
  `syslog.contents`, `igmp_snooping.network_ids`, `doh.server_names`,
  `ips.enabled_categories` and `ips.enabled_networks` now read `[]`
  instead of `null` on an empty controller response. Going the other
  way, `usg.geo_ip_filtering_enabled` now reads `null`, not the old
  mapper's `false`, when the controller's `usg_geo` object is missing
  from the read entirely (an older controller) — an apply still fails
  there either way, with the existing "not supported" diagnostic. All
  of these are Computed attributes, so an apply does not show them as a
  plan diff. A practitioner notices only by looking at state directly —
  `terraform state show`, or an output value that references one of them.
- **`unifi_setting`: `syslog.enabled = true` requires `syslog.ip`.** The
  controller has always rejected that combination with `api.err.Invalid`
  at apply time; `ValidateConfig` now catches it before that, the same
  idiom `unifi_wan`'s `ValidateConfig` uses for its own stopgap. A
  configuration that sets `syslog.enabled = true` without `syslog.ip`
  now fails at plan time instead of apply time.
- **`unifi_firewall_policy.protocol` and `.connection_state_type` validate
  at plan again.** v0.107.0 shipped both fields with their derived
  validators suppressed. go-unifi's field-constraint table was wrong at
  the time — it named a set narrower than what the controller actually
  accepts, including `icmp`, `icmpv6`, and a `CUSTOM` connection state.
  go-unifi v1.110.0 corrects the table: `protocol` now spans 56 IANA
  protocol names plus any numeric protocol number, `connection_state_type`
  gains `CUSTOM`. Both were checked against the controller directly, not
  just against the SDK table. `protocol`'s derived pattern was diffed
  against a measured acceptance matrix built from a live controller. Every
  candidate for `connection_state_type` was created and read back against
  a live controller. Both derived sets match the measured acceptance
  exactly. No configuration a v0.107.0 controller accepted starts failing
  now. A configuration using a value the controller already refused, and
  that used to reach the controller before failing there, now fails at
  `terraform plan` instead.
- **`unifi_vpn_server.dns.servers` is capped at four entries.** The
  controller's DHCP DNS block has exactly four slots. The attribute
  previously had no size validator at all, so a fifth server planned
  cleanly and was silently dropped on write. A configuration listing more
  than four servers now fails at plan instead of losing entries silently.

### ✨ Features

- **`unifi_vpn_server.dns.servers` addresses all four of the controller's
  DHCP DNS slots.** Only the first two were wired before. A third or
  fourth configured server now reaches the controller instead of being
  silently dropped. Upgrading: the first refresh after this release reads
  the two slots the previous provider never addressed. If a configuration
  lists fewer servers than the controller currently holds in those slots,
  the next plan shows their removal, and the following apply clears them.

### 🐛 Bug Fixes

- **`unifi_setting`: a configured empty list or string now actually
  clears the controller's stored value.** The legacy whole-object PUT's
  `omitempty` tags silently dropped a configured `[]` or `""` from the
  write — `syslog.contents`, `syslog.ip`, `syslog.netconsole_host`,
  `igmp_snooping.network_ids`, `doh.server_names`,
  `ips.enabled_categories` and `ips.enabled_networks` among them —
  leaving the controller's existing value in place, and on some of these
  producing an "inconsistent result after apply" on the next read. The
  masked write forces a field the plan configures onto the wire, zero
  value included, so clearing one of these to `[]` or `""` now actually
  reaches and clears the controller.
- **A DNS server removed from `unifi_vpn_server.dns.servers` or
  `unifi_vpn_client.wireguard.dns_servers` is now cleared on the
  controller.** Shortening either list used to leave the dropped server's
  slot untouched on the controller, so a WireGuard client kept receiving
  it even though the configuration no longer listed it. The resource
  kit's `BeforeSend` hook now sees the state a resource held before this
  apply, compares it against the new list, and clears exactly the slots
  the new list no longer covers, in the same masked write the apply
  already sends. Omitting `dns.servers`/`dns_servers` from the
  configuration entirely still leaves the controller's existing servers
  alone — only an explicit list, including an empty one, is authoritative.
- **`unifi_vpn_server.dns.servers` set to an empty list no longer
  re-plans on every subsequent run.** Clearing every configured server
  cleared them on the controller correctly, but the read decoded four
  empty slots as a null value. `dns.servers` is Optional, not Computed,
  so state disagreeing with a configuration that explicitly says `[]`
  showed a diff on every later plan with no way to reach a clean apply.
  A read now returns an empty list instead of null whenever the prior
  configuration named `servers` at all, reserving null for a `dns` block
  that was never part of the configuration.
- **`unifi_site_to_site_vpn`: `remote_subnets = []` with
  `dynamic_routing = true` now applies end to end.** v0.107.0 lifted the
  plan-time restriction on this combination, but the apply still failed
  on the controller: go-unifi's site-VPN encoder tagged
  `remote_vpn_subnets` `omitempty`, which drops an explicit empty list
  the same way it drops an absent one, and the controller rejects the
  field's total absence regardless of `dynamic_routing`. go-unifi
  v1.110.0's `marshalNetwork` drops `omitempty` from `remote_vpn_subnets`
  and `remote_site_subnets` and encodes both through a helper that turns
  a nil or empty slice into an explicit `[]`, so the configured empty
  list now reaches the wire. `apidiff` reported that SDK commit as no API
  change — the hand-written purpose encoder it touches sits outside a
  generated-API diff tool's baseline. Called out here explicitly rather
  than left for the diff to have said nothing.

### 📋 Known Issues

- **`unifi_setting`: an explicit `"0s"` on one of usg's twelve duration
  attributes (`icmp_timeout`, `other_timeout`, `tcp_close_timeout` and
  nine more) fails the apply.** None of the twelve carry a validator, so
  `"0s"` reaches the plan; the masked write then sends the controller a
  literal `0`. A live probe against `icmp_timeout` shows the controller
  silently normalizing that to its own floor (`30`) instead of rejecting
  it outright, so Terraform finds the read-back value disagrees with the
  plan and fails the apply with "Provider produced inconsistent result
  after apply". Fixing it needs a plan-time validator carrying each
  field's real floor, not a change to how a read decodes a zero — the
  controller here never returns zero, so there is no zero value to
  elide, and skipping the write for a configured `"0s"` would still leave
  the plan and the read-back value disagreeing. Whether the legacy
  whole-object PUT hit the same failure was not checked: its `omitempty`
  tag dropped a configured `0` from the write the same way, but what the
  controller does with a *missing* key was not measured, only what it
  does with an explicit one. Only `icmp_timeout` was measured live; the
  other eleven share the same struct, tag and write path and are assumed
  to fail the same way until measured.

### 📖 Documentation

- **`unifi_setting`: the `ntp_server_1` through `ntp_server_4` and
  `igmp_snooping.enabled` descriptions now say what the controller
  actually does with them.** A live-controller probe through this
  branch's own masked write found that setting an NTP server to an
  empty string clears it — the controller stores and returns the
  literal empty value. An earlier probe had found the opposite, but it
  ran through the legacy whole-object PUT, whose `omitempty` tag never
  let an explicit `""` reach the wire at all; the controller was never
  actually asked to store one. Also unchanged from that earlier probe:
  `igmp_snooping.enabled` only takes effect when
  `igmp_snooping.network_ids` also names a network. Neither behavior was
  documented before.

### 🔧 Maintenance

- **`unifi_setting` is now served entirely by the resource kit.** All
  thirteen sections write through the kit's masked-write path: an apply
  names only the fields the configuration sets, so a value changed in the
  controller's own UI in a field the configuration doesn't name is no
  longer overwritten by the next apply. The hand-written read/write loop
  the sections used before is gone.
- **The provider now builds against go-unifi v1.110.0** (up from
  v1.108.0). The bump carries the `DHCPDDNS1..4` slot-clear behind the
  `dns.servers` fixes above (`Network`'s four DHCP DNS fields move to
  `*string`, where `nil` preserves and a pointer to `""` clears), a keyed
  overlay for per-port device overrides (`UpdateDevicePortOverrides`, not
  yet used by this provider), the firewall-policy vocabulary widening and
  the validator-slot fix behind the revalidation above, the site-to-site
  empty-subnet-list encoder change above, and a purpose-shape wire
  baseline that closes the `apidiff` blind spot the site-to-site fix ran
  into, for hand-written wire encoders going forward.
  `FirewallPolicyProtocolValues`, the flat value-list mirror of the old
  four-value protocol set, is removed from the SDK entirely — the
  provider had zero references to it, so nothing else needed to change.
  Also carried in this bump: the resource kit's `BeforeSend` hook now
  receives the model a resource held before the current apply, as a
  parameter, the same way `AfterReceive` already receives it. A hook can
  now compare the new plan against what was actually applied last, not
  just see the new plan in isolation — the DNS-clearing fix above is the
  first hook to use it.

## [v0.107.0] - 2026-08-28

### ⚠️ Breaking Changes

- **`unifi_wan`: `igmp_proxy.downstream` only accepts `all`, `some`, or `none`.** The
  hand-written validator allowed `none`, `lan`, or `guest` — a live-controller probe
  (creating a WAN network with `igmp_proxy_for` set to each value) confirms the
  controller has only ever accepted `all`/`some`/`none` (`api.err.InvalidValue`,
  pattern `all|some|none`, for both `lan` and `guest`). Configurations using `lan` or
  `guest` failed at the controller already; they now fail at plan time instead of
  apply time.
- **`unifi_network.ipv6_client_address_assignment` no longer accepts `slaac-dhcpv6`.**
  v0.45.0 added this attribute with `slaac-dhcpv6` validated live on a 10.4.57
  controller (#232, #233). A live-controller probe against 10.6.101 (creating a
  corporate network with IPv6 enabled and setting the field to `slaac-dhcpv6`) now
  gets `api.err.InvalidValue` (pattern `slaac|dhcpv6`) — the controller itself
  dropped the combined value somewhere between 10.4.57 and 10.6.101; the provider
  isn't narrowing something the controller still accepts. A configuration using
  `slaac-dhcpv6` now fails at plan time instead of apply time.
- **`unifi_firewall_policy`: `protocol` is now validated against the declared
  `ip_version`.** Some protocol names only work under one IP version — `icmp` is
  IPv4-only, `icmpv6` is IPv6-only — but nothing previously stopped a config from
  pairing the wrong one; the mismatch only surfaced at apply time as the
  controller's own "unsupported on IP version" error. A live-controller probe
  against 10.6.101 measured the full accepted set (23 protocol names/numbers
  valid under any `ip_version`, 29 IPv4-only, 6 IPv6-only, one name never
  accepted at all) and a plan-time validator now checks new and existing
  configurations against it. A configuration pairing an out-of-version protocol
  with its `ip_version` now fails at plan time instead of apply time.
- **`unifi_wlan`: `minimum_data_rate_2g_kbps` and `minimum_data_rate_5g_kbps`
  no longer accept an explicit `0`.** Both validators used to list `0` as a
  legal value, on the assumption that zero is a rate a practitioner can
  legitimately request. Testing directly against the controller (bypassing
  Terraform to isolate the exact payload) shows that assumption doesn't
  hold: the controller rejects an explicit `0` for either rate
  unconditionally, with `api.err.InvalidRate`, regardless of
  `minrate_setting_preference` or the derived `*_enabled` flag. A
  configuration setting either field to `0` used to plan cleanly and fail
  at apply; it now fails to plan instead. Leave the attribute unset to let
  the controller assign its own value (e.g. `1000`/`6000` in `auto` mode).
- **`unifi_port_profile`: `poe_mode` only accepts `auto` or `off`.** The
  description advertised `auto`, `passv24`, `passthrough`, or `off`; the
  SDK's own field-constraint table for `PortProfile.poe_mode` has only ever
  listed `auto|off`, and a live-controller probe (creating a port profile
  with `poe_mode` set to `passv24` and to `passthrough`) confirms the
  controller rejects both, with `api.err.InvalidValue: poe_mode must match
  auto|off`. A configuration using `passv24` or `passthrough` failed at the
  controller already; it now fails at plan time instead of apply time.
- **Attribute validators now derive from the controller's own
  field-constraint table (go-unifi's `FieldConstraints`), not hand
  transcription.** 126 attributes gained a validator they didn't have
  before (116 of them a pattern, the rest a value set or a list size), and
  20 `OneOf` value sets changed to match what the controller actually
  accepts — for example, `unifi_dynamic_dns.x_password`
  now rejects a value containing a space, and `unifi_wlan.name` now rejects
  a name longer than 32 characters. A value the controller would already
  have rejected now fails at plan time instead of apply time. Two sets were
  loosened instead: `unifi_firewall_policy.protocol` and
  `.connection_state_type` had their derived `OneOf` suppressed, because the
  table is measurably wrong there (the controller accepts more values,
  including `icmp`/`icmpv6` and a `CUSTOM` connection state, than it lists)
  — both fields are validated by the controller at apply instead.
- **`unifi_wan`: `type = "static"` is refused at plan.** The provider has
  no attributes yet for static WAN addressing (IP, netmask, gateway) and
  go-unifi's wire list has none either, so a static WAN configuration used
  to plan clean and write an unaddressable WAN; `ValidateConfig` now
  rejects it before that can happen. A configuration that previously failed
  at apply now fails at plan instead. Use `type = "dhcp"`, or configure the
  WAN's static address in the UniFi controller directly.

### ✨ Features

- **`unifi_network`: `dhcp_server.ntp_servers` manages the DHCP server's NTP
  addresses.** The SDK carried up to two NTP server addresses for DHCP
  clients, but the attribute was never modeled — `dhcpd_ntp_enabled` toggled a
  setting with no way to supply the addresses it needed. Setting it to an
  empty list won't clear a previously-set value on the controller yet (a
  separate go-unifi wire defect, same class as `dns_servers`'s); adding new
  addresses works.
- **`unifi_network`: `firewall_zone_id` manages the network's zone-based
  firewall zone assignment.** The controller field existed and the provider's
  own encoder already sent it on every write; only the attribute itself was
  missing from the schema.
- **`unifi_network`: `ipv6_aliases` is now a real, working attribute.** It was
  already present in the schema, but nothing backed it: setting it produced no
  validation error, no write to the controller, and a read that came back null
  every time — either a silent no-op or a perpetual diff, depending on the
  plan. It now reads and writes the controller's IPv6 alias list like
  `ip_aliases` does.

### 🐛 Bug Fixes

- **`unifi_site_to_site_vpn`: `remote_subnets` no longer requires at least
  one CIDR unconditionally when `dynamic_routing` is enabled.** A
  dynamic-routing tunnel discovers its own subnets and has no configured
  list to give, so requiring one made no sense — matches upstream's #433.
  **This does not yet make `remote_subnets = []` work end to end**: a
  live probe found the SDK's site-VPN encoder tags the wire field
  `omitempty`, which drops an explicitly empty list the same as an absent
  one, and the controller rejects a create with the field entirely absent
  regardless of `dynamic_routing`. The plan-time restriction is gone —
  matching the intent — but the apply still fails on the controller side
  until the SDK encoder is fixed to send an explicit `[]`; the acceptance
  test for this scenario asserts today's actual (failing) apply, not the
  claim.
- **`unifi_dns_record`: `port` no longer accepts `0`.** The validator let
  `0` through config validation, but the controller's own pattern for this
  field has never matched `0` — a configuration setting `port = 0` planned
  cleanly and then failed at apply with `api.err.InvalidValue`. It now
  fails to plan instead.
- **`unifi_setting`: `mgmt.ssh_username` reads back as an empty string, not null,
  when it is managed and the controller reports it cleared.** Previously an
  empty controller response was mapped to a null value, discarding whatever
  the practitioner had configured and producing a diff on every plan. State
  now records `""` instead of null when the field is managed and the
  controller reports it cleared.
- **`unifi_wlan` creates no longer fail when `dtim_6e`/`dtim_na`/`dtim_ng`,
  the roaming-assistant RSSI thresholds, or the minimum data rates are left
  unset.** The provider force-emitted an explicit `0` for each of these on
  every create where they were unset, and the controller rejects a literal
  `0` for all of them (`api.err.InvalidValue`/`InvalidRate`) — every create
  that left any of them unset failed. Unset values now stay off the wire
  instead.
- **`unifi_vpn_client` import no longer adopts the controller-echoed
  WireGuard `private_key`/`preshared_key` into state.** The write-only
  guard that nulls a controller echo only ran when a prior state existed;
  `terraform import` leaves the WireGuard object's prior null on its first
  read, so that branch never ran and the echoed keys landed straight in
  state. Both keys are now nulled whenever there is no prior, not only
  when the last apply used the write-only path.
- **`unifi_client`: concurrent applies sharing a new `qos_rate` usergroup
  name no longer create duplicate usergroups.** The create-on-miss lookup
  checked only the current request's own snapshot, with no lock and no
  re-list, so N concurrent applies for the same name each saw a miss and
  each created a group. The create-on-miss path is now serialized and
  re-checks after acquiring the lock.
- **`unifi_firewall_zone` data source now errors on a duplicate name
  instead of silently returning one of them.** It used to scan the zone
  list and return the first name match; the resource's own name-based
  import already refused the same ambiguity. The data source is now routed
  through the same lookup, so both surfaces agree.

### 📖 Documentation

- **Generated resource docs no longer show a leaked template artifact in their
  Import section.** A stray Go string-concatenation fragment in
  `templates/resources.md.tmpl` rendered literally into every generated
  resource doc's Import section, breaking the surrounding link and code-span
  formatting there.

### 🔧 Maintenance

- **The provider now builds against go-unifi v1.108.0** (up from v1.106.0).
  The bump is additive (apidiff clean, no breaking Go API changes) and
  brings the masked-update methods (`UpdateSettingFields` and its
  per-object siblings), the `FieldConstraints` tables the validator
  derivation above reads from, and the network encoded-field tables
  (`NetworkEncodedFields`, `NetworkEncodesField`, `NetworkPurposes`). No
  source changes were needed.

## [v0.106.0] - 2026-08-28

### 🔧 Maintenance

- **The provider now builds against go-unifi v1.106.0, locked to UniFi
  Network 10.6.101** (up from 10.4.57, pinned by v1.105.1). The schema this
  provider serves is byte-identical to v0.105.0's, confirmed by a golden
  snapshot comparison, and the full live acceptance suite passes 702/2/0
  against UniFi Network 10.6.101 — the same result v0.105.0 gets, with
  no test changes. Nothing behaves differently on this bump. Upgrading
  needs no configuration change.

**28 new controller fields exist at 10.6.101 and are deliberately not
exposed yet** (162 per-surface policy decisions across 22 policy files) —
each is a reviewed decision to defer, not an oversight:

- `unifi_wlan`: `multicast_suppressor_mode`.
- `unifi_firewall_group`: a URL-fed dynamic address group's fields —
  `description`, `source`, `update_interval_seconds`, `url`.
- `unifi_port_profile` (resource and data source): `ld_mode`.
  `unifi_device`'s per-port overrides mirror the same field set and gained
  it too, plus `sd_wan_underlay_port`, `sd_wan_underlay_port_networkconf_id`,
  `trusted_port_mac`, and `unit_id`.
- `unifi_network`, `unifi_wan`, `unifi_vpn_client`, `unifi_vpn_server`, and
  `unifi_site_to_site_vpn` (all built on the SDK's shared network struct):
  a Wi-Fi-uplink WAN group (`is_wifi_tethering`, `uplink_band`,
  `uplink_identity`, `uplink_security`, `uplink_ssid`,
  `x_uplink_password`), `wan_pppoe_rfc4638_enabled`, `sdwan_underlay`, a
  site-to-site local-subnets group (`local_vpn_networkconf_ids`,
  `local_vpn_subnets`, `local_vpn_subnets_mode`), and
  `openvpn_compression_disabled`.
- `unifi_device` and the `unifi_port` action: `lcm_status`,
  `outlet_power_cycle_on_internet_loss_seconds`, and a
  battery-management-system override, `vbms_override`.
- `unifi_setting`: `auto_speedtest`'s `speed_test_mode` and `wan_list`, and
  `igmp_snooping`'s `auto_unknown_traffic_handling`. Two settings sections
  the controller now reports, `test_and_commit` and
  `super_application_degradation`, aren't modeled by this provider at all.

**Contributor-facing tooling changes:**

- The acceptance harness derives its controller image tag from the SDK's
  `UnifiVersion` instead of a hardcoded string (override with
  `UNIFI_TEST_CONTROLLER_IMAGE`), and waits on the image's own healthcheck
  before logging in rather than racing it.
- A policy file whose bootstrap digest has gone stale from an SDK bump is
  now re-pinned by the compiler automatically. A corrupt digest is still
  refused.
- `sdk-bootstrap` now records the SDK version `go.mod` actually resolves,
  including through a replace, so nothing needs to be kept in sync by
  hand.
- A `go.mod` directory replace — the state while developing against an
  untagged SDK — now fails a test, so it can't reach a merge.

---

## [v0.105.0] - 2026-08-26

v0.102.0 and v0.103.0 were never published as releases of their own, so
this section consolidates every practitioner-visible change since v0.101.2:
the resource-kit migration and the fixes it required, plus the changes
reconciled from upstream for this line.

### 🐛 Bug Fixes

- **Six attributes the controller owns were being overwritten by a value the
  provider invented.** Each carried a static schema default, which Terraform
  fills in before the provider is consulted — so a configuration that never
  mentioned the attribute still planned the default, and the write path sent
  it, replacing whatever the controller actually held.

  | resource | attribute | controller held | provider wrote |
  | --- | --- | --- | --- |
  | `unifi_wan` | `type` | `static` | `dhcp` |
  | `unifi_wlan` | `minrate_setting_preference` | `manual` | `auto` |
  | `unifi_network` | `lte_lan` | `false` | `true` |
  | `unifi_network` | `ipv6_interface_type` | a real interface type | `none` |
  | `unifi_network` | `dhcp_v6_server.dns_auto` | `true` | `false` |
  | `unifi_radius_profile` | `use_usg_auth_server` | `true` | `false` |

  Each default is dropped and `UseStateForUnknown` added, so omitting the
  attribute now keeps whatever the controller holds. If you added an explicit
  value to work around one of these, it can be dropped. Upgrading plans no
  changes against existing state.

- **`unifi_network`: a `dhcp_v6_server` block could not be applied unless the
  IPv6 attributes were stated explicitly.** Two faults compounded here, not
  one: `ipv6_interface_type` defaulting to `none` (see above) was switching
  IPv6 off, taking `dhcp_v6_server.enabled` down with it; and
  `ipv6_static_subnet` and `dhcp_v6_server.start`/`.stop` are controller-assigned
  but were `Optional` without `Computed`, so a configuration omitting them
  planned null while a read brought the controller's value back — an apply
  Terraform refuses as an inconsistent result. All three are now `Optional +
  Computed`.

- **`unifi_wlan`: a configuration that omits `ap_group_ids` could not complete
  an apply at all.** The controller always returns an AP group, so declaring
  `ap_group_ids` (and `network_id`) as `Optional` without `Computed` told
  Terraform the practitioner owns a value the provider actually assigns. Both
  are now `Optional + Computed` with `UseStateForUnknown`.

- **`unifi_wlan`: changing `minrate_setting_preference` to `auto` failed the
  apply.** Handing the minimum data rates to the controller makes it
  recompute them, but the rate attributes promised Terraform the stored
  value would survive regardless. They now stay at their stored value except
  when that sibling is changing, and are left unknown only then.

- **`unifi_wlan`: a data rate the controller does not report is no longer
  recorded as `0`.** Zero is a rate a practitioner can legitimately request,
  so treating "the controller said nothing" as zero recorded a value
  indistinguishable from one the controller actually gave.

- **Deleting a resource the controller no longer holds now succeeds, on
  every surface the shared resource engine serves.** A destroy's goal state
  is already reached once the object is gone; reporting an error there used
  to leave a practitioner with a resource in state that Terraform would not
  release and no way to remove it short of an edit by hand. Six surfaces'
  behaviour changed as a direct result of moving onto the shared engine:
  `unifi_dns_record`, `unifi_network`, `unifi_radius_user`, `unifi_vpn_client`,
  `unifi_vpn_server` and `unifi_wlan`. Surfaces still hand-written —
  `unifi_site`, `unifi_wan`, `unifi_wireguard_peer` among them — keep their
  own delete semantics until they migrate.

- **Nested configuration blocks could not be written at all.** Every nested
  block in the schema — `dhcp_server` on `unifi_network`, `wireguard` on both
  VPN resources, `source`/`destination` on `unifi_traffic_route`, and 49
  others — was declared as a distinct generated Go type that the runtime
  never actually produced a value of, so Terraform rejected any apply that
  set one of those blocks with a value-conversion error. 52 bindings across
  15 packages were affected; the served schema was unchanged by the fix,
  because none of those bindings carried behaviour beyond the framework's
  own plain object type. The 35 custom types that carry real validation
  (MAC addresses, durations, IP addresses and prefixes) were kept.

- **`unifi_network`: `setting_preference` no longer plans itself back to
  `auto`.** It shipped with a static default, so a network the controller
  held as `manual` planned a change back to `auto` on every run the default
  applied. It is now `Optional + Computed` with no default, matching
  `purpose` on the same resource.

- **`unifi_network`: creating a `third_party_gateway` network with no DHCP or
  IGMP option set now succeeds.** The post-write read used to copy the
  planned `setting_preference` through unchanged, which stopped being safe
  once its default was removed; it now resolves from the controller's
  answer, the same treatment `multicast_dns` and the IPv6 attributes already
  had.

- **`unifi_device`: adopting a device now keeps the adoption result and the
  configured name.** Immediately after an adopt, the controller can still
  report the previous adoption state and name, because it settles both
  asynchronously; the provider used to read that stale response back over
  its own successful adoption. A later refresh still picks up whatever the
  controller settles on.

- **`unifi_site_to_site_vpn`: `pfs = false` and `dynamic_routing = false` now
  reach the controller.** The go-unifi SDK bump below fixed a defect where a
  `false` for `ipsec_pfs`/`ipsec_dynamic_routing` was silently dropped from
  the wire, so either setting could be turned on but never off through this
  provider. If your configuration already sets `pfs` or `dynamic_routing` to
  `false`, the next apply now actually disables it on the controller —
  previously that was a no-op the provider couldn't detect.

### 📋 Known Issues

- **`unifi_vpn_server` still drops the third and fourth DNS servers.** Most
  of the cause is in the `go-unifi` SDK, whose marshaller emits only two of
  four slots; the provider's own mapper and declared wires stop at two as
  well, so closing this needs an SDK release and a provider change together.

- **Six hand-written resources still update with a whole-object write.**
  `unifi_bgp`, `unifi_dynamic_dns`, `unifi_power_supervisor`, `unifi_setting`,
  `unifi_site` and `unifi_wireguard_peer` send the entire object on every
  apply, so any field their mappers do not assign travels to the controller
  as its Go zero. This predates this release; a surface leaving the list is
  a deliberate fix, one joining it fails the build.

### 📖 Documentation

- **`unifi_network`'s `lte_lan` description no longer promises a default it
  does not have**, now that the default above is gone. It explains what the
  old default did wrong instead.

- **This release's schema changes are enumerated in this entry, with a
  state upgrader where one is required:** `lte_lan`'s description, and
  `ap_group_ids`, `network_id`, `ipv6_static_subnet`, `dhcp_v6_server.start`
  and `.stop` becoming Computed.

### 🔧 Maintenance

- **Twenty managed resources are now served by a shared resource engine**
  (`client`, `device`, `firewall_rule`, `network`, `port_forward`,
  `port_profile`, `radius_user`, `site_to_site_vpn`, `static_route`,
  `traffic_route`, `vpn_client`, `vpn_server` and `wlan` joined seven
  already-migrated surfaces this release), rather than each implementing its
  own create/read/update/delete/import by hand. The engine's write paths are
  masked by default — an update names only the attributes it changes and
  leaves everything else alone — with one exception: `unifi_device`'s create
  is an adoption patch rather than a whole-object write, because a device
  exists with its full configuration before Terraform ever names it. The
  served schema is unchanged by the migration beyond the changes declared
  above.

- **`unifi_firewall_policy` and `unifi_site_to_site_vpn` have acceptance
  tests for the first time.**

- **The provider now builds against go-unifi v1.105.1** (up from v1.103.0).
  Additive-only for every surface this provider maps: no exported field,
  method, or wire behaviour this provider relies on was removed or changed
  shape, beyond the `unifi_site_to_site_vpn` fix above. go-unifi's
  `FirewallPolicy` gained `app_ids`/`app_category_ids` and two new
  `matching_target` values (`APP`, `APP_CATEGORY`) — application-based
  firewall matching — which this provider does not expose yet. That's a
  reviewed decision to defer, not an oversight; it stays on the list for a
  future release.

**Reconciled from upstream:** write-only attribute support lands as a
capability of the shared resource engine. `unifi_wlan`'s `passphrase_wo`
does not use it, though — the attribute doesn't own a wire of its own for
the engine's write-only field kind to bind to, so it stays hand-rolled in
the descriptor's own `BeforeSend`/`AfterReceive` hooks instead. Four
upstream items were reconciled against this provider's own behaviour and
landed this release:

- `unifi_vpn_client` gained a write-only WireGuard private key, but not
  on the engine's write-only capability: the attribute nests inside the
  `wireguard` block, out of reach of `WriteOnlyStringField`'s
  top-level-only model accessor, so it's wired by hand in a
  `BeforeSend` hook that reads the value from the request config.
- `unifi_firewall_policy`'s `schedule` was reconciled against a second,
  independently-developed implementation of the same attribute, with one
  schema shape retained and both sets of test cases passing against it.
- `unifi_firewall_zone` gained import by name.
- A handful of smaller behaviour ports landed: `unifi_port_profile`
  clearing `native_networkconf_id`, `unifi_client` clearing `fixed_ip`
  with an empty string, and `unifi_client` no longer echoing a stale
  `local_dns_record` when it is disabled.

---

## [v0.101.2] - 2026-08-02

### 🐛 Bug Fixes

- **`unifi_port_profile`: make `tagged_networkconf_ids` an exact tagged-VLAN set.** Port profiles store Custom tagged VLANs as the inverse `excluded_networkconf_ids` list, but the provider accepted an include-list it could neither send nor read. Applying one dropped the requested set, could put the profile into the opposite controller configuration, and then failed with `Provider produced inconsistent result after apply`. The provider now lists the site's VLAN networks, writes the complement, and reconstructs the actual tagged set on refresh and import. An empty include-list maps to the UI's Block All mode. `tagged_vlan_mgmt = "auto"` maps to Allow All. The raw exclusion list remains available for existing configurations, but it cannot be configured together with the exact include-list. A VLAN created in the same apply is discovered on the following refresh, and that next apply adds it to the exclusions.

- **`unifi_port_profile`: keep forwarding mode consistent with tagged-VLAN mode.** The controller stores Allow All with `forward = "all"`, Block All with `"native"`, and Custom with `"customize"`. The provider now derives that pairing when `forward` is omitted and rejects conflicting explicit combinations instead of accepting a plan the controller will normalize after apply.

### ✨ Features

- **The `unifi_port_profile` data source now reports the stored VLAN mode, actual tagged-network set, and raw exclusion set.** `tagged_networkconf_ids` is derived from the site network inventory instead of always returning null. `tagged_vlan_mgmt` and `excluded_networkconf_ids` expose the controller representation when it matters.

---

## [v0.101.1] - 2026-08-02

### 🐛 Bug Fixes

- **`unifi_wlan`: fix `roaming_assistant_na_enabled` and `roaming_assistant_6e_enabled` planning themselves off.** Both shipped in v0.101.0 with `Default: false`. A default is applied before the controller is consulted, so any WLAN that already had roaming assistance enabled planned a change turning it off the moment the attribute was absent from the configuration — which is every configuration written before v0.101.0. Both are now `Optional + Computed` with no default and `UseStateForUnknown`, so leaving them out keeps whatever the controller holds. Upgrading from v0.101.0 removes the spurious diff. No configuration change is needed, and anyone who added an explicit `= true` to work around it can drop it again.

### 🔧 Maintenance

- **A schema test now pins every `Optional + Computed` attribute that also carries a `Default`.** That combination is what caused the bug above and #323 before it: `Computed` says the controller may own the value, and a `Default` overrides it. The inventory lives in `unifi/testdata/optional_computed_defaults.txt` (166 attributes), and a new one fails the build until it is added deliberately. The list is a record of what still needs checking against a live controller, not a set of approved patterns.

---

## [v0.101.0] - 2026-08-01

### ⚠️ Breaking Changes

- **`unifi_device`: `radio_table.assisted_roaming_enabled` and `radio_table.assisted_roaming_rssi` are removed.** UniFi Network 10.x dropped the per-radio assisted roaming setting — the controller no longer stores or returns either field, so the attributes could only report a value the provider had made up. The equivalent control moved to the WLAN and is exposed in this release as `unifi_wlan.roaming_assistant_na_enabled` / `roaming_assistant_na_rssi` and the `_6e_` pair. Existing state is migrated by a schema upgrader (v1 → v2), so no manual state edit is needed, but a configuration that sets either attribute now fails to plan and has to be updated.

### ✨ Features

- **`unifi_setting`: enable the site's RADIUS server with `radius.enabled`.** A `unifi_vpn_server` that authenticates against the controller's own accounts rather than an external RADIUS server points at the built-in `Default` profile, and the controller holds those accounts in its own RADIUS server. Create one while that server is off and it answers `api.err.RadiusServerNotEnabled`. The UI enables it inline, prompting for the pre-shared key as you create the VPN server. The provider's `radius` block exposed the ports, secret and accounting toggle but not the switch itself, so a configuration could not reach the same state. A VPN server pointing at an external RADIUS profile is unaffected and needs nothing extra.

    ```hcl
    resource "unifi_setting" "radius" {
      radius = {
        enabled = true
        secret  = "..."
      }
    }

    resource "unifi_vpn_server" "ovpn" {
      depends_on       = [unifi_setting.radius]
      radiusprofile_id = data.unifi_radius_profile.default.id
      # ...
    }
    ```
- **`unifi_wlan`: manage the roaming assistant.** Four new `Optional + Computed` attributes — `roaming_assistant_na_enabled` / `roaming_assistant_na_rssi` for 5GHz, `roaming_assistant_6e_enabled` / `roaming_assistant_6e_rssi` for 6GHz. The assistant disconnects a client whose signal drops below the threshold so it reassociates with a closer AP. The two RSSI ranges are not the same: 5GHz accepts `-80` to `-60`, 6GHz accepts `-90` to `-70`. These replace the per-radio `unifi_device` attributes removed above.

### 🐛 Bug Fixes

- **`unifi_network`: `dhcp_guarding` now takes effect on corporate and guest networks.** Two separate faults had to be fixed. The network encoder sent `dhcpguard_enabled` without the `dhcpd_ip_1..3` trusted-server slots the controller requires alongside it, so the controller rejected creates and updates with `api.err.MissingIPAddress` — including an unmodified round trip, which left an already-guarded network unmanageable once created. Underneath that, the provider sent `setting_preference = "auto"` (the attribute's default), and on `auto` the controller manages the advanced block itself and stores `false` for `dhcpguard_enabled` however it was sent. That write returns success, so the setting silently never applied. The trusted-server slots and the paired `dhcpd_mac_1..3` are now sent, and `setting_preference` switches to `manual` on its own when the plan needs it (below).
- **`unifi_network`: settings the controller only honors under `setting_preference = "manual"` now switch it automatically.** On `auto` the controller discards `dhcpguard_enabled`, `igmp_snooping` and the `dhcpd` DNS, NTP and time-offset toggles, storing `false` whatever the payload said, and re-enables its built-in DHCP server, which turns `dhcp_relay` off. All of it failed silently, so a configured DHCP DNS server was stored and never handed out. `setting_preference` already switched to `manual` for `dhcp_relay`. It now also switches when the plan enables `igmp_snooping`, `dhcp_guarding`, or any of the three `dhcp_server` toggles. Only a `true` triggers it, and an explicitly configured `setting_preference` is still left alone. **This shows up as a one-time plan diff** (`setting_preference` `"auto"` → `"manual"`) for an existing network that enables any of those and does not set `setting_preference` itself. Set `setting_preference = "auto"` explicitly to keep the old behaviour, at the cost of those settings continuing to have no effect.
- **`unifi_network`: WAN and vlan-only networks stop losing fields on a round trip.** WAN dropped `setting_preference` and `ipv6_setting_preference`, vlan-only dropped `mdns_enabled`. Reading one of these networks and writing it back discarded the stored value, so for vlan-only, disabling mDNS and then saving any other change turned it back on.
- **`unifi_network`: `enabled = false` now works on a vlan-only network.** The encoder previously forced `enabled=true` for that purpose and ignored the field, so a disabled vlan-only network could not be created and a read-modify-write silently re-enabled one.
- **`unifi_network`: corporate and guest networks no longer pin `dhcpd_leasetime`, `gateway_type` and `networkgroup`.** The encoder substituted `86400`, `"default"` and `"LAN"` when these were left unset. The controller supplies `networkgroup` itself and stores nothing for the other two, so a network now follows whatever default applies rather than the encoder's choice.
- **`unifi_ap_group`: fix `device_macs` written as `AA-BB-CC-DD-EE-FF` failing the apply.** The controller returns MACs lower-case and colon-separated, and the create and update paths overwrote the configured value with that form, so an apply of a config written any other way ended in `Provider produced inconsistent result after apply`. A refresh rewrote it the same way. The attribute's element type does compare MACs semantically, but a set identifies its members by their string value, so that never reached the set. Create, update and refresh now keep the representation already in state when the controller returns the same addresses, and take the controller's when the membership actually differs. Rewriting an applied `aa:bb:…` as `AA-BB-…` also plans empty: Terraform never consults semantic equality while building a plan, so `device_macs` became `Optional + Computed` and a plan modifier holds the stored value when the configured addresses match.
- **`unifi_vpn_server`: fix creating an OpenVPN server failing with `api.err.InvalidPayload` (400).** `openvpn.encryption_cipher` accepted and defaulted to `AES_256_GCM`, which the controller does not take: it answers `api.err.InvalidValue` naming the pattern `AES_256_CBC|BF_CBC`, and the SDK has declared that same pair all along. Every OpenVPN server that did not override the default therefore failed to create. The default is now `AES_256_CBC` and `AES_256_GCM` is no longer offered — a configuration that sets it explicitly now fails validation with the accepted values rather than a 400 from the controller. The create also stopped sending the controller-generated `x_ca_crt`, `x_ca_key`, `x_dh_key` and `x_server_crt` as empty strings, which is wrong independently of the cipher.

### 🔧 Maintenance

- **go-unifi updated to v1.101.0**, which is where the network encoder fixes above come from. Two settings objects moved on the controller as part of UniFi Network 10.x: geo IP filtering left the `usg` setting for a separate `usg_geo` object, and IPS suppression left `ips` for `ips_suppression`. The Terraform schema is unchanged — `usg.geo_ip_filtering_*` and `ips.suppression_alerts` / `suppression_whitelist` stay exactly where they were, and no state migration is required — but the provider now reads and writes those attributes through the new objects. Two consequences: a controller that does not expose them reports an explicit error when the attributes are configured (it previously wrote them to an endpoint that quietly ignored them), and the first plan after a controller upgrade may re-apply an existing geo IP filtering config once. Geo IP filtering attributes left unset in Terraform are no longer written at all, so a configuration set in the controller UI survives.

---

## [v0.55.0] - 2026-07-10

### ✨ Features

- **`unifi_ap_group`: manage AP group membership.** Full CRUD, complementing the existing read-only data source. Which APs belong to a group was fixed in the controller UI: the data source could read a group, but nothing could create or edit one, so `unifi_wlan.ap_group_ids` could only reference groups built by hand. The resource writes membership through the v2 `apgroups` API. `device_macs` reuses the `unifi_client` MAC type, so `AA-BB-…` and `aa:bb:…` read back equal rather than churning the plan on every refresh. Import takes the group ID, or `site:id` for a non-default site (#359, go-unifi#52).

### 🐛 Bug Fixes

- **`unifi_firewall_policy`: fix creating a policy that matches an IP group failing with `api.err.EmptyFirewallDestinationIps` (400).** A `source`/`destination` referencing an address group via `ip_group_id` (#316) must be sent with `matching_target_type = "OBJECT"`, but the #293 derivation back-filled an empty type as `SPECIFIC` for any non-ANY match — and on create the type is never controller-assigned, so every create with `ip_group_id` was rejected and only literal `ips` worked. A group reference now derives `OBJECT`, also overriding a stale `""`/`"ANY"`/`"SPECIFIC"` carried in state so switching an existing policy from literal `ips` to a group reference works on update too; a controller-assigned `OBJECT`/`LIST` is still preserved (#365, #316, #293)
- **`unifi_device`: carry `switch_vlan_enabled`, `radio_table[].vwire_enabled`, and `mesh_sta_vap_enabled` in the update PUT.** The update PUT was assembled from a minimal `Device` that dropped several configured fields, so the controller never received them and every apply that set one failed with `inconsistent result after apply` (`was cty.True, but now cty.False`). Fixed for: `switch_vlan_enabled` (the "Port VLAN" toggle, e.g. an AP with a built-in switch, where the toggle is what makes VLAN tagging take effect on the built-in ports); `radio_table[].vwire_enabled` (the "Mesh Parent" toggle — the whole `radio_table` was omitted from the minimal PUT, dropping every radio sub-field); and `mesh_sta_vap_enabled` (the "Mesh Connect" toggle, newly added to the `unifi_device` schema as an `Optional + Computed` bool). All are now carried in the PUT body when configured. `omitempty` (at every level, including `radio_table`) keeps a `false`/empty off the wire, so it never disturbs the controller default. Verified against a real controller (#363)
- **`unifi_device` / `unifi_setting`: stop controller-managed lists churning to "known after apply" on unrelated edits.** Several `Optional + Computed` lists were replanned as `(known after apply)` whenever any other field on the same resource changed — a spurious diff (the same class as #338). They now use `UseStateForUnknown`, keeping their prior value unless explicitly changed: `unifi_device` `radio_table` and `outlet_overrides`, and `unifi_setting` `contents` (syslog facilities), `server_names` (DoH), `enabled_categories` / `enabled_networks` (IPS), and `network_ids` (IGMP snooping).
- **`unifi_ap_group`: allow empty membership and stop empty groups reading back as `null`.** `device_macs` was `Required` with a `SizeAtLeast(1)` validator, and the read mapped an empty member list to `SetNull` — so a group the controller legitimately allows to have zero members (the API returns 201 for an empty membership) could not be authored, and importing one surfaced as an empty-vs-`null` inconsistency. `device_macs` now accepts an empty set and reads empty back as an empty set. The built-in default "All APs" group (which the controller marks read-only) is documented as non-editable through the resource.

---

## [v0.54.1] - 2026-07-05

### 🐛 Bug Fixes

- **`unifi_radius_profile`: make `auth_server` / `acct_server` `ip` optional so the default profile can be imported.** The controller-managed default RADIUS profile (created when a gateway RADIUS/VPN service is enabled, with `use_usg_auth_server = true`) returns a server entry without an IP. `ip` was `Required`, so re-declaring an imported profile failed with `The argument "ip" is required`, and an empty IP read back as `""` instead of null. `ip` is now `Optional` and an absent IP maps to null, so the default profile round-trips cleanly (#356)

---

## [v0.54.0] - 2026-07-02

### ✨ Features

- **`unifi_network`: expose the network `purpose` (`corporate`, `guest`, `vlan-only`).** A new `Optional + Computed` attribute. The provider previously hard-coded `corporate` (or `vlan-only` for a `third_party_gateway`), so a `guest` network could not be authored and a controller-assigned guest purpose was silently fought on every apply. `purpose` is now sent when configured and read back from the controller. **Note:** on Zone-Based-Firewall controllers the purpose is coupled to the firewall zone — a `guest` network only keeps `purpose = "guest"` while it belongs to the guest/Hotspot zone (assign it there via `unifi_firewall_zone`); placed in a non-guest zone the controller rewrites it back to `corporate`. `third_party_gateway = true` still forces `vlan-only` for backward compatibility (#276)
- **`unifi_firewall_policy`: make `connection_state_type` / `connection_states` author-settable.** Both attributes were `Computed`-only, so setting them returned `Invalid Configuration for Read-Only Attribute` — you could not author a policy scoped to a specific connection state. They are now `Optional + Computed`: leave them unset and the controller manages them as before, or set `connection_state_type = "CUSTOM"` with `connection_states = ["NEW", …]` (or `RESPOND_ONLY`) to author, for example, a `NEW`-only logging/deny policy that coexists with stateful returns in a zone-based firewall. Values are validated (`ALL`/`RESPOND_ONLY`/`CUSTOM`; states `NEW`/`ESTABLISHED`/`RELATED`/`INVALID`) and still round-trip on update (#351)
- **`unifi_wan`: expose `networkgroup` (`WAN`, `WAN2`, …).** A new computed-by-default attribute identifying which WAN group an interface belongs to. The provider previously hard-coded `wan_networkgroup`/`attr_hidden_id` to `WAN`, so updating a **secondary** uplink (`WAN2`) collided with the primary and the controller rejected the PUT (`api.err.WanConfigurationForNetworkGroupAlreadyExists`). The group is now read from the controller and preserved in the update payload (`UseStateForUnknown`, so an imported `WAN2` needs no explicit config), making multi-WAN setups manageable (#334)

### 🐛 Bug Fixes

- **`unifi_network`: fix `inconsistent result after apply` on `multicast_dns` for non-vlan-only networks.** Some controllers (notably UniFi OS gateways) ignore the per-network `mdns_enabled` flag and always store `false`, so a configured `true` conflicted with the post-apply read. The corporate-network read path now preserves the configured value (the vlan-only path already did), falling back to the controller's value only when it was left unset (#282)
- **`unifi_wan`: fix `inconsistent result after apply` on `wan_dslite_remote_host_auto`.** The controller can force this field back to `true` server-side, so the post-apply read conflicted with a user-configured `false`. The create/update paths now re-assert the configured DS-Lite values on the post-apply state (the update path applied its write-preserve before the API round-trip, so the controller value won); the next refresh still reconciles with the controller (#281)
- **`unifi_firewall_policy`: stop `source`/`destination` match lists churning to "known after apply" on unrelated edits.** Changing any other field (e.g. `index` or `protocol`) replanned `network_ids`, `client_macs`, `ips` and `web_domains` as `(known after apply)` — showing a spurious diff and risking the controller recomputing them. These Computed attributes now use `UseStateForUnknown`, so they keep their prior value unless explicitly changed (#338)
- **`unifi_device`: fix LED updates failing with `inconsistent result after apply`.** The update PUT body was assembled as a minimal device that dropped the LED override fields (`led_override`, `led_override_color`, `led_override_color_brightness`), so the controller kept the old values and the post-apply read conflicted with the plan. They are now included in the PUT, and — because the controller applies LED changes to APs asynchronously — the update path also re-asserts the planned LED values on the post-apply state, leaving the next refresh to reconcile with the controller (#337)
- **`unifi_device`: fix `mgmt_network_id` (Network Override) never persisting.** The update PUT was assembled from a minimal `Device` that dropped a configured `mgmt_network_id`, so the controller never received it: every apply that set it failed with `inconsistent result after apply`, and the per-device management VLAN could not be set through the provider. The field is now carried in the PUT body when configured. `omitempty` keeps a null value off the wire, so it never reintroduces the #177 zero-value rejection. The tag-upstream-first connectivity requirement documented in #330 still applies (#329)
- **`unifi_wan`: fix `inconsistent result after apply` on `dns` address fields (`primary`, `secondary`, `ipv6_primary`, `ipv6_secondary`).** When no DNS server is configured the controller persists and returns an empty string `""`, but these Optional fields plan as `null`, so the post-apply read conflicted with the plan (e.g. after import with IPv6 DNS preference `auto`). The read now normalizes `""` (and a nil pointer) to `null`, so unset addresses stay null and a real address still round-trips (#333)
- **`unifi_firewall_policy`: make `index` read-only to stop `inconsistent result after apply` and a perpetual diff.** Pinning `index` failed: the controller ignores a client-supplied value and always appends the policy at the end of its source/destination zone-pair, so the post-apply read (e.g. `10010` → `10020`) conflicted with the plan and then looped forever. Verified against a real UniFi OS 10.x controller — the supported integration API rejects `index` as input and exposes no reorder operation, so policy ordering cannot be managed through the provider. `index` is now `Computed` (controller-assigned) and the provider no longer sends it; reorder policies in the UniFi UI if needed (#348)

---

## [v0.53.0] - 2026-06-24

### ✨ Features

- **`unifi_firewall_policy`: match an IP group on `source`/`destination`.** A new `ip_group_id` attribute references a `unifi_firewall_group` of type address-group (used with `matching_target = "IP"` and `matching_target_type = "OBJECT"`), alongside the existing `port_group_id`. Backed by a go-unifi change adding the `ip_group_id` field to the firewall-policy source/destination structs (#316)
- **`unifi_dns_record`: support `NS` records.** `record_type` now accepts `NS`, enabling Forward Domain entries (delegating a domain to another name server). Schema, validator, docs and an example were updated (#318, #319)

### 🐛 Bug Fixes

- **`unifi_firewall_policy`: fix `inconsistent result after apply` on `source`/`destination` `matching_target_type` when updating a policy (e.g. changing `action`).** This field is firmware-derived: the controller (and the provider's own derivation for #293) may set it to a concrete value during the update PUT (e.g. `""` → `"SPECIFIC"` for a non-ANY match), which the planned value cannot anticipate when the prior state still carries an empty type. The update path now re-asserts the planned value on the post-apply state, leaving the next refresh to reconcile it with the controller (#324)
- **`unifi_wlan`: fix `inconsistent result after apply` on controller-managed fields.** `minimum_data_rate_2g_kbps`/`minimum_data_rate_5g_kbps` defaulted to `0`, but the controller assigns its own value in `auto` mode (e.g. `1000`/`6000`); they are now `Computed` (via `UseStateForUnknown`) instead of statically defaulted. `radius_profile_id` and `bc_filter_list` were `Optional`-only yet the controller populates them on its own, so they too became `Optional + Computed`. When these are left unset, the controller's value is now accepted instead of conflicting with a `0`/`null` plan (#323)

### 📚 Documentation

- **`unifi_device`: document the `mgmt_network_id` tag-upstream-first requirement.** Setting the Network Override tags the device's management onto the target VLAN; if that VLAN is not tagged on the device's upstream port the device drops off and the apply fails with an inconsistent-result error. The description now spells out the two-step apply (tag the uplink first, then set `mgmt_network_id`) (#329, #330)

---

## [v0.52.4] - 2026-06-17

### 🐛 Bug Fixes

- **`unifi_firewall_zone`: create no longer fails with "Unrecognized field default_zone" (400) on UniFi Network 10.4.x.** The server-computed `default_zone` was always serialized into the create request; it is now omitted (modeled as `*bool` in go-unifi) and only read back as a computed attribute (#310)

### 📚 Documentation

- **`unifi_network`: clarify that `subnet` sets the gateway IP.** A custom gateway is already supported — the host portion of `subnet` is the gateway (e.g. `10.0.10.254/24` → gateway `.254`); it need not be the first usable address (#308, #309)

---

## [v0.52.3] - 2026-06-17

### 🐛 Bug Fixes

- Fix operation timeouts for the list resources, and add acceptance tests for them

---

## [v0.52.2] - 2026-06-16

### 🐛 Bug Fixes

- **`unifi_firewall_policy`: set `matching_target_type` for specific matches.** Switching a `source`/`destination` from `matching_target = "ANY"` to a specific target (e.g. `"IP"`) left `matching_target_type` empty, so the update was rejected with `api.err.MissingFirewallPolicySourceMatchingTargetType (400)`. The provider now sends `SPECIFIC` for a non-ANY match (preserving a controller-assigned `OBJECT`/`LIST`) (#293)

---

## [v0.52.1] - 2026-06-16

### 🐛 Bug Fixes

- **`unifi_setting`: stop serializing `0` for unset numeric fields.** An unset Optional+Computed integer was sent as `0`, which the controller rejects (e.g. syslog `netconsole_port: 0` → `400 api.err.InvalidPayload`). The provider now omits `syslog.port`/`syslog.netconsole_port`, `lcm.brightness`/`lcm.idle_timeout`, and `ips` alert `gid`/`id` when unset (#303)

---

## [v0.52.0] - 2026-06-16

### ✨ Features

- **`unifi_setting` `mgmt` block — full management settings** (#274): `advanced_feature_enabled`, `auto_upgrade_hour`, `debug_tools_enabled`, `direct_connect_enabled`, `unifi_idp_enabled`, `wifiman_enabled`, `ssh_username`, `ssh_password` (sensitive), `ssh_auth_password_enabled`. Configured fields are overlaid onto the controller's current settings, so unset fields are preserved.
- **`unifi_setting` `ips` block — signature alert suppression** (#275): new `suppression_alerts` list (`category`, `gid`, `id`, `signature`, `type`) with a nested `tracking` list (`direction`, `mode`, `value`).

---

## [v0.51.0] - 2026-06-16

### ✨ Features

- **`unifi_client`: new read-only `last_ip` attribute** — the most recent IP the controller has seen for the client (#287)
- **`unifi_setting`: new `auto_speedtest` block** — periodic internet speed test (`enabled`, `cron_expr`) (#272)
- **`unifi_setting`: six more setting categories** (#273):
  - `dpi` — Deep Packet Inspection (`enabled`, `fingerprinting_enabled`)
  - `lcm` — device display (`enabled`, `brightness`, `idle_timeout`, `sync`, `touch_event`)
  - `network_optimization` — automated network optimization (`enabled`)
  - `ntp` — time servers (`ntp_server_1..4`, `setting_preference`)
  - `syslog` — remote rsyslog (`enabled`, `ip`, `port`, `contents`, `log_all_contents`, `debug`, `this_controller`/`this_controller_encrypted_only`, `netconsole_*`)
  - `country` — regulatory `code`

---

## [v0.50.0] - 2026-06-16

### ⚠️ Breaking Changes

- **`unifi_firewall_policy` `source.port`/`destination.port` are now strings** (were numbers). Update configs from `port = 161` to `port = "161"`. Existing state is migrated automatically by a schema upgrader, so no manual action is required. This is what fixes #288 below and adds comma-separated port lists (#286).

### ✨ Features

- **List resources for 19 more managed resources** (5 → 24 listable), enabling `terraform query` / config-driven import workflows: `radius_user`, `dns_record`, `dynamic_dns`, `radius_profile`, `firewall_group`, `port_forward`, `static_route`, `traffic_route`, `wan`, `vpn_client`, `vpn_server`, `wireguard_peer`, `device`, `client_qos_rate`, `site`, `power_supervisor`, `firewall_rule`, `network`, `port_profile` (#277, #279)
- **Per-resource operation timeouts** — resources and data sources now accept a standardized `timeouts` block (create/read/update/delete) (#285)
- **`unifi_firewall_policy` ports accept a comma-separated list** (e.g. `"80,443"`) and round-trip correctly on import (#286)

### 🐛 Bug Fixes

- **`unifi_firewall_policy`: a portless source/destination no longer freezes the gateway firewall.** A policy with `port_matching_type = ANY` was serialized with `port = "0"`, which current UniFi OS rejects (valid ports are 1–65535) — silently dropping the *entire* firewall ruleset while `apply` reported success. Portless endpoints now omit the port field entirely (#288)
- **`unifi_wlan`: `enhanced_iot = true` no longer fails with "provider produced inconsistent result after apply".** When enhanced IoT is enabled the controller forces `iapp_enabled`, `wpa3_support`, `wpa3_transition`, `pmf_mode` and `dtim_ng`; the provider now pins those fields to the controller's values so apply and subsequent plans stay consistent (#283)

### 🔧 Maintenance

- CI: gate `golangci-lint` on newly-introduced issues only, so a `latest`-tracking linter no longer blocks every PR on pre-existing findings, and clear the existing findings in the test suite (#294)
- CI: workflow cleanup, coverage reporting, and stricter dependency linting (#278, #285)
- Build(deps): bump `golangci/golangci-lint-action` 8 → 9.2.1 (#291) and `codecov/codecov-action` 5 → 7 (#289)

---

## [v0.49.0] - 2026-06-12

### ✨ Features

- **New `unifi_power_supervisor` resource — UniFi Device Supervisor** (UniFi Network 10.2+). Watch a device's heartbeat and have the controller automatically power-cycle its upstream PoE source after a silence threshold. Reference the supervised device by `device_mac`; set the `heartbeat_interval` / `silence_threshold` / `power_off_duration` timings (seconds). The controller resolves the upstream PoE port automatically (`power_sources` is computed). Full CRUD + import by `id`, `site:id`, or the device's MAC. Backed by a new go-unifi v2 client; live-validated on UniFi Network 10.4.57. Note: the supervised device must be powered by a controller-manageable PoE port — a non-PoE uplink is rejected with `PORT_NOT_POE_CAPABLE` (#244)

### 🐛 Bug Fixes

- **Surface the controller's actual error message on v2 API failures.** Errors from the v2 API (firewall policy/zone, wireguard peer, power supervisor) previously showed only a bare `(400 Bad Request)` because the SDK parsed only the v1 error shape. The underlying go-unifi SDK now reads the v2 error body too, so failures include the controller's reason and code (e.g. `api.err.PurePoeRequiresUplinkException: … PORT_NOT_POE_CAPABLE`)

---

## [v0.48.0] - 2026-06-12

### ✨ Features

- **`unifi_firewall_policy`: allow `protocol = "icmp"` / `"icmpv6"`.** The protocol validator only accepted `all`/`tcp`/`udp`/`tcp_udp`, so zone-based firewall ICMP policies could not be planned even though the controller (UniFi Network 10.4.57) accepts and returns them. The firmware-managed `icmp_typename` / `icmp_v6_typename` fields are already round-tripped, so the validator was the only blocker. Note: the controller rejects `create_allow_respond = true` for ICMP policies (`FirewallPolicyCreateRespondTrafficPolicyNotAllowed`) — keep it `false` and add an explicit reverse policy for the reply (#259)

### 🐛 Bug Fixes

- **`unifi_device`: stop a single `port_override` from wiping every other port.** The UniFi `PUT /rest/device/<id>` treats `port_overrides` as a full-replace array, and the provider sent only the declared subset — so declaring one port silently dropped all other ports' overrides back to the default VLAN (a port carrying e.g. an NVR on a CCTV VLAN would lose connectivity). The provider now merges the declared `port_override` blocks (by `index`) onto the device's current overrides before the PUT, making `port_override` **partial management**: manage only the ports you declare, leave the rest untouched. Removing a block stops managing that port but does not reset it (#266)

---

## [v0.47.2] - 2026-06-12

### 🐛 Bug Fixes

- **`unifi_site`: fix provider panic when importing/reading with an unmatched identifier.** Importing a site by an identifier that is neither a 24-hex controller id nor a known site name (e.g. the UUID shown in the UI / Integration API) crashed the provider with a nil-pointer dereference. The read paths now return cleanly on not-found, and `siteToModel` guards against a nil site. Import docs clarify the supported forms (24-hex `_id` or `name=<site-name>`) (#261)
- **`unifi_wan`: fix spurious plan diff after import.** Two read quirks made an imported WAN unable to reach `No changes` without an apply: `vlan.id` was read as null (so it always wanted `+ id = 0`) and is now mapped to the schema default `0`; and `provider_capabilities` (the detected line rate) became `Optional + Computed` with `UseStateForUnknown`, so omitting it from config no longer tries to clear it (#262)

---

## [v0.47.1] - 2026-06-11

### 🔒 Security

- **Stop leaking secrets in error messages.** A failed create/update embedded the raw request payload in the error — including `x_wireguard_private_key`, `x_passphrase`, and `x_ipsec_pre_shared_key` in cleartext — exposing them in terminal scrollback and CI logs. The underlying go-unifi SDK now redacts sensitive fields from payloads in error messages (#256)

### 🐛 Bug Fixes

- **`unifi_vpn_server`: generate the WireGuard `private_key` when unset.** The controller does not generate one (it rejects creation with `api.err.WireguardMissingPrivateKey`) despite the schema marking the field optional/computed. The provider now generates a valid key at create time, and the subnet docs note that the **gateway** form (`10.x.0.1/24`) is required, not the network address (#255)

- **`unifi_network`: fix `inconsistent result after apply` / perpetual diffs on the IPv6 RA/PD attributes.** Networks that carry controller-set RA/PD values (`ipv6_ra`, `ipv6_ra_priority`, `ipv6_ra_preferred_lifetime`, `ipv6_ra_valid_lifetime`, `ipv6_pd_start`, `ipv6_pd_stop`, `ipv6_pd_auto_prefixid_enabled`) — common even on v4-only networks — drifted forever (e.g. `ipv6_ra: true -> false`, `ipv6_pd_start: "::2" -> null`) and could fail apply. These are now `Optional + Computed` with `UseStateForUnknown`, and unset values are no longer serialized as `""`/`0`, so controller-normalized values are preserved instead of clobbered. Extends the v0.47.0 fix to `unifi_network` (#253)
- **`unifi_network`: fix create failing with `api.err.InvalidPayload` when `ipv6_client_address_assignment` is unset.** The attribute (added in v0.45.0) is `Optional + Computed`, so on create it was serialized as an empty string `""`, which the controller rejects — breaking network creation unless the field was pinned to a value. It is now omitted from the payload when unset (#252)
- **`unifi_wan`: allow `type_v6 = "slaac"`.** The validator only accepted `dhcpv6`/`static`/`disabled`, but the controller also supports `slaac` — and **requires** it when the IPv6 delegation type is `single_network` (`api.err.SingleNetworkMustBeSLAAC` otherwise). This blocked enabling IPv6 on the WAN for ISPs that deliver it by Router Advertisement (e.g. Free/Freebox in bridge mode). Validated live on UniFi Network 10.4.57 (#250)

---

## [v0.47.0] - 2026-06-11

### ✨ Features

- **`unifi_firewall_policy`: match traffic by domain/FQDN.** A new `web_domains` attribute on `source` and `destination` (used with `matching_target = "WEB"`) lets a policy filter on hostnames. Backed by a go-unifi change that adds the `web_domains` field and the `WEB` matching target to the firewall-policy schema (#242)

### 🐛 Bug Fixes

- **`unifi_firewall_policy`: actually send/read `network_ids` and `client_macs`.** These match fields were exposed in the schema but never wired to the API — the provider dropped them on write and forced them to `null` on read. They now round-trip like `ips` (#242)
- **`unifi_device`: fix `Provider produced inconsistent result after apply` that broke every device update.** Write-only attributes never returned by the controller (`forget_on_destroy`, `allow_adoption`) are no longer clobbered to `null` by prior state (notably after an import), and the LED attributes (`led_override`, `led_override_color`, `led_override_color_brightness`) now preserve their configured value when the controller does not echo them back. All five gained `UseStateForUnknown` plan modifiers (#243)
- **`unifi_port_profile`: fix `inconsistent result after apply` on `stp_port_mode` and `excluded_networkconf_ids`.** `stp_port_mode` is now actually round-tripped to/from the controller (it was forced to `null` and never sent), and both attributes became `Optional + Computed` with `UseStateForUnknown` so controller-computed values no longer conflict with the plan (#245)
- **`unifi_wlan`: fix `inconsistent result after apply` on `dtim_ng`/`dtim_na`/`dtim_6e` and `iapp_enabled`.** The DTIM fields became `Optional + Computed` so controller defaults (e.g. `1`/`3`/`3`) are accepted when unset, and `iapp_enabled` dropped its static `false` default (the controller may return `true`) in favor of `Optional + Computed` + `UseStateForUnknown` (#245)

---

## [v0.46.0] - 2026-06-11

### ✨ Features

- **New `unifi_site_to_site_vpn` resource** — manage a UniFi manual site-to-site IPsec VPN (`purpose = site-vpn`, `vpn_type = ipsec-vpn`). Exposes the tunnel essentials (`peer_ip`, `interface`, `key_exchange`, `remote_subnets`, `pre_shared_key`) plus the full `profile = customized` IKE/ESP tuning surface (encryption, hash, DH groups, lifetimes, PFS, dynamic routing, route distance). The pre-shared key supports a write-only variant (`pre_shared_key_wo`, Terraform 1.11+). Backed by a go-unifi fix that completes the previously-stubbed site-VPN marshaler. Validated live on UniFi Network 10.4.57 (#78, #239)

### 🧹 Maintenance

- Added a regression unit test for the `unifi_device` `port_override` refresh crash fixed in v0.45.1, and removed a duplicate initialization left by merging the parallel fix (#236, #240)

---

## [v0.45.1] - 2026-06-11

### 🐛 Bug Fixes

- `unifi_device`: fix a refresh/plan crash (`Value Conversion Error … types.ListType[!!! MISSING TYPE !!!]` on `tagged_networkconf_ids`) that hit any device with `port_override` blocks. The override read path now initializes the list to a typed null. Note: `tagged_networkconf_ids` is not yet round-tripped (it reads as null) pending the field being added to the go-unifi SDK (#235, #237)

---

## [v0.45.0] - 2026-06-10

### ✨ Features

- **`unifi_network.ipv6_client_address_assignment`** — new optional+computed attribute to declaratively pin how clients on a network obtain an IPv6 address: `slaac` (SLAAC only), `dhcpv6` (DHCPv6 only), or `slaac-dhcpv6` (both). UI: Networks → IPv6 → Client Address Assignment. Backed by a go-unifi fix that emits the field in the corporate/guest marshalers (it was decode-only before). Validated on a live UniFi Network 10.4.57 controller (#232, #233)

### 🐛 Bug Fixes

- **Login rate-limit resilience** — username/password auth no longer fails with `Unable to Create HTTP Client` when several back-to-back operations (`init → import → plan → plan → apply`) exhaust the controller's `POST /api/auth/login` rate-limit. The SDK now surfaces HTTP 429 and retries login with a dedicated budget that honors `Retry-After`. API-key auth is unaffected (it skips login) (#231)

---

## [v0.44.0] - 2026-06-10

### ✨ Features

- **Site-level IGMP snooping** — manage the `igmp_snooping` site setting (`enabled` + `network_ids`) through the `unifi_setting` resource. On UniFi Network 10.3.x+ the effective IGMP snooping toggle moved from the per-network object to this site setting; advanced querier/flood options configured in the UI are preserved across updates (#164)

### 🐛 Bug Fixes

- `unifi_firewall_policy`: round-trip `connection_states` so a policy whose `connection_state_type` is `CUSTOM` updates successfully — the provider previously sent an empty state list and the firmware rejected it with HTTP 400 (#227)

---

## [v0.43.1] - 2026-06-10

### ✨ Features

- `unifi_radius_user`: derive the assigned VLAN from `network_id`, so MAC-based authentication (MAB) hands out the correct VLAN without hand-setting the tunnel attributes (#226)
- `unifi_radius_user`: support moving a deprecated `unifi_account` in place via a `moved` block — no more destroy/recreate or hand-edited state when migrating, since both are backed by the same RADIUS account (#222, #224)

### 🐛 Bug Fixes

- `unifi_firewall_policy`: round-trip the firmware-required fields (`connection_state_type`, `icmp_typename`, `icmp_v6_typename`, and the source/destination `matching_target_type`) so a zone-based UPDATE no longer fails with HTTP 400 on UniFi OS 5.1.x / Network 10.x (#220, #221, #223)
- `unifi_device`: write `op_mode` for non-default ports so SFP+ link aggregation (LAG) actually forms, while still skipping it on gateways (UDM) that reject `op_mode` on a PUT (#213, #225)

---

## [v0.43.0] - 2026-06-09

### ✨ Features

- **New `unifi_wireguard_peer` resource** — manage WireGuard VPN peers (the "clients" of a WireGuard server network), with full CRUD and import (#194)
- **New `unifi_firewall_zone` resource** — create and manage zone-based firewall zones (UniFi OS 8.x+) and their network membership, alongside the existing data source (#214, #218)
- **IPv6 network configuration** on `unifi_network` — static IPv6 subnet, Router Advertisement (`ipv6_ra*`), Prefix Delegation (`ipv6_pd_*`) and a DHCPv6 server block (#158)
- **WLAN private pre-shared keys (PPSK)** — per-key passphrases each optionally bound to a network/VLAN (#47, #212)
- **WLAN write-only passphrase** `passphrase_wo` (Terraform 1.11+) so the secret is used at apply time but never persisted to state (#201)

### 🐛 Bug Fixes

- `unifi_device`: read `radio_table` `channel`/`tx_power` returned as numbers by UniFi 10.x controllers — previously broke device read/import with an unmarshal error (#112)
- `unifi_device`: stop resetting `state`/`adopted` in the update payload, fixing writes on UDM / Dream Machine gateways (#177)
- `unifi_network`: keep `dhcp_relay` enabled by pinning a manual `setting_preference` (#208)
- `unifi_network`: stop forcing `multicast_dns = true` at create, which caused an "inconsistent result after apply" on UniFi OS gateways (#209)
- `unifi_network`: make `subnet` optional for vlan-only networks (#124)
- `unifi_network`: tolerate string-encoded boolean flags such as `dhcpd_enabled` from some controllers (#65)
- `unifi_network`: send `vlan_enabled` so create/update with a VLAN no longer fails with `api.err.VlanUsed` (#76, #85)
- `unifi_port_forward`: stop perpetual drift when the `source_limiting` block is omitted (#187)
- `unifi_firewall_policy`: support SPECIFIC port matching via a `port` attribute (#207)
- `unifi_wlan`: stop `mac_filter` drift, populate `wlangroup_id`, and stabilize `minimum_data_rate` (#200, #203)
- `unifi_dns_record`: make `record_type` required (#197)
- `unifi_port_profile`: expose forward/native/tagged VLANs in the data source schema (#196)
- `unifi_radius_user`: allow `tunnel_type` 13 (VLAN) (#193)
- `unifi_client`: zero-diff import/create for `blocked`/groups/`qos_rate` (#174)
- `unifi_client_info`: don't fail with 404 on controllers where the active-clients endpoint is unavailable (#121)
- structured logging via a dedicated subsystem (#168)

### 🔧 Build & CI

- run `gosec` on dependabot PRs and on `go.mod`/`go.sum` changes so dependency bumps can satisfy the code-scanning gate (#204, #205)
- dependency updates: testcontainers/compose, terraform-plugin-testing, grouped go modules, and GitHub Actions (#206, #166)

### 📄 Documentation

- clarify what `lte_lan` does (#202)
- document that `ipv6_pd_start`/`ipv6_pd_stop` are required for prefix-delegation networks (#215)

---

## [v0.41.20] - 2026-03-08

### 💥 Breaking Changes

#### `unifi_network` Resource Replaced

The `unifi_network` resource has been replaced with the modernized `unifi_virtual_network` implementation, which is now renamed to `unifi_network`.

**What changed:**

* The old `unifi_network` resource (flat attribute schema with `purpose`, `vlan_id`, `dhcp_start`, `dhcp_stop`, etc.) has been removed
* The `unifi_virtual_network` resource has been renamed to `unifi_network`
* The new `unifi_network` resource uses nested attributes (`dhcp_server`, `dhcp_relay`, `dhcp_guarding`) instead of flat prefixed fields
* The `unifi_network` data source is unchanged

**Migration guide:**

* Replace `purpose = "corporate"` — the new resource defaults to corporate purpose
* Replace `vlan_id` with `vlan`
* Replace `subnet` value format — now uses `cidrtypes.IPv4Prefix` (e.g., `"192.168.1.1/24"`)
* Replace flat DHCP fields (`dhcp_start`, `dhcp_stop`, `dhcp_enabled`) with nested `dhcp_server` block
* Replace `purpose = "vlan-only"` with `third_party_gateway = true`
* Remove `purpose`, `network_group`, and `vlan_enabled` attributes (no longer needed)
* WAN-specific attributes are no longer part of this resource — use `unifi_wan` instead

**Example migration:**

```hcl
# Before (old unifi_network)
resource "unifi_network" "vlan" {
  name         = "my-vlan"
  purpose      = "corporate"
  subnet       = "10.0.0.1/24"
  vlan_id      = 10
  dhcp_start   = "10.0.0.6"
  dhcp_stop    = "10.0.0.254"
  dhcp_enabled = true
}

# After (new unifi_network)
resource "unifi_network" "vlan" {
  name   = "my-vlan"
  subnet = "10.0.0.1/24"
  vlan   = 10

  dhcp_server = {
    enabled = true
    start   = "10.0.0.6"
    stop    = "10.0.0.254"
  }
}
```

**Other changes:**

* **Removed**: Old `unifi_network` resource and tests
* **Updated**: Examples for `unifi_client`, `unifi_port_profile`, and `unifi_wlan` to use new schema
* **Updated**: Documentation regenerated with new schema and examples

---

## [v0.41.19] - 2026-03-07

### 🔧 Improvements

#### Client Resource Enhancements

This release adds bulk import capability to the `unifi_client` resource, building on the expanded client list support introduced in v0.41.18.

**Changes**

* **New Example**: Added bulk import example (`examples/resources/unifi_client/bulk-import.tf`)
  * Demonstrates how to manage multiple client devices using a tfquery data file
* **New Example**: Added bulk import tfquery configuration (`examples/resources/unifi_client/bulk-import.tfquery.hcl`)
* **Improved**: Enhanced `unifi_client` resource with additional attributes and fixes
* **Docs**: Updated client list resource and port action documentation

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.18...v0.41.19>

---

## [v0.41.18] - 2026-03-07

### 🚀 New Features

#### New Data Sources

This release introduces two new list-style data sources for querying UniFi network clients and network member groups.

##### `unifi_client_list` (List Data Source)

A new list data source that provides a rich, queryable view of all UniFi network clients.

* Query and filter clients by various attributes
* Supports bulk operations and data-driven configurations
* Includes comprehensive tests

##### `unifi_network_members_group_list` (Data Source)

A new data source for listing network member groups.

**Other Changes**

* **Improved**: Enhanced `unifi_client` resource with additional attributes (158 additions)
* **Updated**: go-unifi dependency version bump
* **Fixed**: Minor fixes to `unifi_virtual_network_resource` and `unifi_vpn_client_resource`
* **Added**: New data source examples for `unifi_client_list` and `unifi_network_members_group_list`

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.17...v0.41.18>

---

## [v0.41.17] - 2026-02-26

### 🐛 Bug Fixes

#### Dynamic DNS Identity Field Fix

* **Fixed**: `bug: Fix identity in dynamic dns` — corrected the identity field in the Dynamic DNS resource that was broken since v0.41.13

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.16...v0.41.17>

---

## [v0.41.16] - 2026-02-26

### 🐛 Bug Fixes

#### UniFi Client Fix

* **Fixed**: Additional fixes to the `unifi_client` resource following the v0.41.15 update

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.15...v0.41.16>

---

## [v0.41.15] - 2026-02-26

### 🐛 Bug Fixes

#### UniFi Client Update

* **Fixed**: Updated `unifi_client` resource to resolve issues introduced in v0.41.13

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.14...v0.41.15>

---

## [v0.41.14] - 2026-02-26

### 🐛 Bug Fixes

#### Network Data Source Fix

* **Fixed**: `bug: Fix Network Data Source` — resolved a regression in the `unifi_network` data source introduced in v0.41.13

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.13...v0.41.14>

---

## [v0.41.13] - 2026-02-22

### 🔧 Maintenance

#### go-unifi Dependency Update and Provider Refactor

This release updates the go-unifi client library and significantly refactors the provider configuration code.

**Changes**

* **Updated**: go-unifi dependency version bump
* **Refactored**: Significant cleanup of `provider.go` (removed 92 lines of legacy code, -81 net lines)
* **Updated**: Provider tests updated to reflect new provider configuration
* **Fixed**: Minor fixes to `setting_resource.go`

> ⚠️ **Warning**: This release introduced regressions that were fixed in v0.41.14–v0.41.17:
>
> * **Network Data Source** had issues (fixed in v0.41.14)
> * **UniFi Client** had issues (fixed in v0.41.15–v0.41.16)
> * **Dynamic DNS** identity field was broken (fixed in v0.41.17)
>
> **Upgrade recommendation**: If upgrading from v0.41.12, skip directly to v0.41.17 or later.

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.12...v0.41.13>

---

## [v0.41.12] - 2026-01-25

### 🐛 Bug Fixes & 📄 Documentation

#### Client Data Source Fix and Documentation Update

* **Fixed**: `bug: Fix client data source` — resolved field mapping issues in the `unifi_client` data source
* **Fixed**: `Fix pointer` — corrected a nil pointer issue
* **Docs**: Updated generated documentation

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.11...v0.41.12>

---

## [v0.41.11] - 2026-01-25

### 🐛 Bug Fixes

#### DNS Port Fix

* **Fixed**: `bug: Fix DNS port` — corrected the port used for DNS queries in the provider

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.10...v0.41.11>

---

## [v0.41.10] - 2026-01-22

### 🐛 Bug Fixes

#### go-unifi Version Fix

* **Fixed**: `bug: Fix go-unifi version` — pinned the correct go-unifi dependency version to resolve compatibility issues introduced in v0.41.9

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.9...v0.41.10>

---

## [v0.41.9] - 2026-01-22

### 🚀 New Features & 🔧 Improvements

#### New WireGuard VPN Client Resource, WAN/WLAN Refactoring, and Expanded Tests

This release adds the `unifi_vpn_client` resource for WireGuard VPN configuration, refactors the WAN and WLAN resources for better code quality, and significantly expands test coverage.

**New Features**

* **NEW**: `unifi_vpn_client` resource (`unifi/vpn_client_resource.go`, 667 lines)
  * WireGuard VPN client configuration support
  * Dual configuration modes:
    * **File mode**: Upload a complete WireGuard configuration file
    * **Manual mode**: Configure peer settings directly (public key, endpoint, allowed IPs)
  * DNS servers support (1–2 entries required in manual mode)
  * Auto-mode detection based on nested configuration structure
  * Preshared key support for enhanced security
  * Sensitive field handling for private keys and configuration content
  * Flexible import formats: `id`, `name=<name>`, `site:id`, `site:name=<name>`
  * Complete CRUD operations with comprehensive error handling

**Improvements**

* **WAN Resource Refactoring**: Migrated to pointer-based API calls, simplified null value handling, reduced code verbosity (net -22 lines)
* **WLAN Resource Refactoring**: Converted to pointer-based API patterns, cleaner enabled state checks (net -16 lines)

**Testing**

* **New**: VPN client acceptance tests (file mode, manual mode with DNS, preshared key)
* **New**: Virtual network acceptance tests (basic VLAN, DHCP server, guest network)

**Files Changed**

* `unifi/vpn_client_resource.go` (NEW, 667 lines)
* `unifi/vpn_client_resource_test.go` (NEW, 211 lines)
* `unifi/virtual_network_resource_test.go` (NEW, 185 lines)
* `unifi/wan_resource.go` (+242/-264)
* `unifi/wlan_resource.go` (+11/-27)

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.8...v0.41.9>

---

## [v0.41.8] - 2026-01-16

### 🔧 Dependency Updates

#### Security and Dependency Bumps

* **Updated**: `github/codeql-action` from 3.29.0 to 4.31.10 (major version bump via Dependabot)
* **Updated**: `github.com/containerd/containerd/v2` from 2.1.4 to 2.1.5 (security patch, indirect dependency)

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.7...v0.41.8>

---

## [v0.41.7] - 2026-01-16

### 🔧 Improvements

#### CodeQL Security Scanning and Query/Actions Fixes

* **Added**: CodeQL analysis workflow configuration for automated security scanning
* **Fixed**: `feat: Fix query and actions` — resolved issues with list resource queries and action handling
* **Fixed**: `chore: Fix formatting and generation` — corrected code formatting and regenerated provider documentation

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.6...v0.41.7>

---

## [v0.41.6] - 2026-01-16

### 🚀 New Features

#### Client Info Data Source

* **Added**: `feat: Added Client Info` — new `unifi_client_info` data source for retrieving detailed information about a specific network client by MAC address or hostname

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.5...v0.41.6>

---

## [v0.41.5] - 2026-01-15

### 🐛 Bug Fixes & Build Improvements

#### Client Info Data Source Fix and GoReleaser Update

This release fixes the `unifi_client_info` data source and updates the release pipeline for proper Terraform Registry integration.

**Changes**

* **Fixed**: `unifi_client_info` data source field mapping and model alignment
* **Updated**: GoReleaser configuration with Terraform Registry support
* **Added**: `terraform-registry-manifest.json` for proper Terraform Registry integration
  * This enables correct discovery by the Terraform Registry

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.4...v0.41.5>

---

## [v0.41.4] - 2026-01-15

### 🚀 New Features

#### Terraform Plugin Framework Migration (Stable Release) and Client Info Data Sources

This is the stable release of the Terraform Plugin Framework migration, incorporating all the work from the beta and RC pre-releases.

**Changes since v0.41.3**

* **Migrated**: Full provider migration from Terraform Plugin SDK v2 to Terraform Plugin Framework via the MUX adapter — allows both old SDK resources and new Framework resources to coexist
* **Added**: `unifi_client_info` data source (single-client lookup by MAC/hostname)
* **Added**: `unifi_client_info_list` data source (bulk client info queries)
* **Breaking**: `unifi_user` renamed to `unifi_client`; `unifi_user_group` renamed to `unifi_client_group`
* **Added**: `unifi_wan` resource for full WAN interface configuration
* **Improved**: `unifi_wlan` resource with major schema and behavior improvements
* **Added**: Structured logging via `unifi/logger.go`
* **Fixed**: GoReleaser configuration and Terraform Registry manifest

## What's Changed

* Pivot to Plugin Framework via the MUX Framework by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/17>
* feat: Migrate to Terraform plugin framework by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/50>

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.3...v0.41.4>

---

## [v0.41.4-rc3] - 2026-01-06

### ⚠️ BREAKING CHANGES

#### Renamed `unifi_user` → `unifi_client` and `unifi_user_group` → `unifi_client_group`

This release candidate introduces a **breaking rename** of the user-related resources and data sources to better reflect their purpose in UniFi terminology.

**Breaking Changes**

| Old Name | New Name |
|----------|----------|
| `unifi_user` (resource) | `unifi_client` (resource) |
| `unifi_user_group` (resource) | `unifi_client_group` (resource) |
| `unifi_user` (data source) | `unifi_client` (data source) |
| `unifi_user_group` (data source) | `unifi_client_group` (data source) |

> **Migration**: Replace all references to `unifi_user` with `unifi_client` and `unifi_user_group` with `unifi_client_group` in your Terraform configurations.

**Other Changes**

* **Added**: WAN resource (`unifi_wan`) documentation and import examples
* **Updated**: go-unifi dependency

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.4-rc2...v0.41.4-rc3>

---

## [v0.41.4-rc2] - 2026-01-06

### 🚀 New Features & Bug Fixes

#### New WAN Resource, WLAN Improvements, and Acceptance Test Fixes

This release candidate adds the `unifi_wan` resource, significantly improves `unifi_wlan`, and fixes the acceptance test suite for the new plugin framework.

**New Features**

* **NEW**: `unifi_wan` resource (`unifi/wan_resource.go`, ~1129 lines)
  * Full WAN interface configuration management
  * Import support
  * Comprehensive documentation
* **Improved**: `unifi_wlan` resource with major enhancements (319 additions)
* **Added**: Structured logging (`unifi/logger.go`)
* **Improved**: `unifi_network` resource with bug fixes and schema improvements

**Bug Fixes**

* Fixed acceptance tests to work with the new plugin framework
* Updated `unifi_site` resource with framework compatibility fixes
* Updated Dependabot configuration for automated dependency management

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.4-rc1...v0.41.4-rc2>

---

## [v0.41.4-rc1] - 2025-12-31

### 🚀 Release Candidate: Terraform Plugin Framework Migration

This release candidate marks the first RC of the full migration from Terraform Plugin SDK v2 to the Terraform Plugin Framework, delivered via the MUX adapter so old and new resource implementations can coexist.

**Changes**

* **Migrated**: Provider core pivoted to Terraform Plugin Framework via the MUX (protocol multiplexer) adapter
* **Maintained**: Full backward compatibility with all existing resources during the migration period

## What's Changed

* Pivot to Plugin Framework via the MUX Framework by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/17>
* feat: Migrate to Terraform plugin framework by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/50>

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.3...v0.41.4-rc1>

---

## [v0.41.4-beta2] - 2025-11-18

### 🔧 Improvements

#### Optional Provider Configuration

This beta release makes provider configuration fields optional, allowing more flexible authentication configuration via environment variables.

**Changes**

* **Improved**: Provider configuration fields are now optional (previously required)
  * All fields can now be configured via environment variables (`UNIFI_API_URL`, `UNIFI_USERNAME`, `UNIFI_PASSWORD`, `UNIFI_API_KEY`, etc.)
  * This enables cleaner CI/CD configurations without hardcoded provider blocks
* **Added**: Expanded `unifi_device` resource documentation with full attribute reference

> **Note**: This is a beta release for the Terraform Plugin Framework migration. See v0.41.4-beta1 for the full feature list.

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.4-beta1...v0.41.4-beta2>

---

## [v0.41.4-beta1] - 2025-11-18

### 🧪 Beta: Terraform Plugin Framework Migration

Initial beta release of the Terraform Plugin Framework migration. This beta introduces the new plugin framework architecture while maintaining compatibility with all existing resources.

**Changes**

* **Migrated**: Provider core to Terraform Plugin Framework via the MUX adapter
* **Refactored**: Multiple resources updated to use the new plugin framework patterns

## What's Changed

* Pivot to Plugin Framework via the MUX Framework by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/17>
* Plugin-framework-migration by @appkins in <https://github.com/ubiquiti-community/terraform-provider-unifi/pull/19>

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.3...v0.41.4-beta1>

---

## [v0.41.3] - 2025-06-19

### 🚀 New Features

#### API Key Authentication Support and Code Quality Improvements

This release introduces **API Key authentication** as an alternative to username/password authentication, providing enhanced security and convenience for automated deployments. It also includes extensive code quality improvements across the provider.

**New Features**

* **New `api_key` provider configuration**: Authenticate using API keys instead of username/password
* **Environment variable support**: Use `UNIFI_API_KEY` environment variable for CI/CD pipelines
* **Automatic fallback**: When API key is provided, username/password fields are ignored
* **Validation**: API keys are validated to ensure they meet minimum length requirements (32+ characters)

```terraform
provider "unifi" {
  api_key = var.api_key    # or use UNIFI_API_KEY env var
  api_url = var.api_url
  site    = "default"
}
```

**Code Quality Improvements**

* **Fixed 60+ golangci-lint issues** across data sources and resources
* **Enhanced type safety**: All type assertions now include proper error checking to prevent runtime panics
* **Improved error handling**: Return values from `d.Set()` calls are now properly handled
* **Parameter validation**: Function parameters validated with appropriate error messages

**Migration from Username/Password**

Existing configurations using username/password will continue to work unchanged. This release is **fully backward compatible**.

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.2...v0.41.3>

---

## [v0.41.2] - 2024-07-31

### 🔧 Build & Release Fixes

#### GoReleaser and Workflow Updates

* **Updated**: GoReleaser configuration to fix release artifact generation
* **Updated**: Release workflow permissions and configuration
* **Fixed**: Version bump and cleanup of release tooling

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/compare/v0.41.1...v0.41.2>

---

## [v0.41.1] - 2024-07-31

### 🚀 Initial Release of Community Fork

#### DNS Record Resource, WireGuard, and Provider Modernization

This is the initial release of the `ubiquiti-community/terraform-provider-unifi` fork, establishing the project foundation with new resources, updated tooling, and a clean dependency structure.

**New Features**

* **Added**: `unifi_dns_record` resource for managing DNS records in UniFi controllers
* **Added**: WireGuard VPN configuration support
* **Updated**: DNS record resource with improved field handling

**Infrastructure**

* **Updated**: Go module versions and dependency versions
* **Removed**: Vendored dependencies in favor of Go modules
* **Added**: Dependabot configuration for automated dependency management
* **Updated**: Release workflow permissions
* **Added**: Provider documentation

**Full Changelog**: <https://github.com/ubiquiti-community/terraform-provider-unifi/commits/v0.41.1>

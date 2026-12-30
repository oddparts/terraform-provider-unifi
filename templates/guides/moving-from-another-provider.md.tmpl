---
page_title: "Moving from ubiquiti-community/unifi or paultyng/unifi"
subcategory: ""
description: |-
  Change provider source without touching the controller, keeping state from ubiquiti-community/unifi or importing again.
---

# Moving from ubiquiti-community/unifi or paultyng/unifi

State written by `ubiquiti-community/unifi` 0.70.2 loads in this provider, in
releases after v0.118.3. Move it to the new address and adjust the
configuration. State from `paultyng/unifi` has not been tried: remove those
resources and [import them again](#importing-instead). Neither way changes the
controller until you apply.

## Moving from ubiquiti-community/unifi

### 1. Back up the state

```shell
tofu state pull > before-move.tfstate
```

State written by this provider cannot be read by
`ubiquiti-community/unifi` again, so this file is the way back.

### 2. Remove what this provider does not have

This provider has no `unifi_device_port` (use `port_override` on
`unifi_device`) or `unifi_traffic_matching_list` resource, and no
`unifi_teleport` data source. `unifi_firewall_group` manages the same lists as
`unifi_traffic_matching_list`: `port-group` for ports, `address-group` for IPv4
and `ipv6-address-group` for IPv6 addresses. `unifi_content_filter` is called
`unifi_content_filtering` here. State of `unifi_qos_rule` and `unifi_wan_sla`
is not converted. Run `tofu state rm` on each such resource, and
[import](#importing-instead) the matching lists, content filters, QoS rules and
WAN SLA profiles afterwards.

### 3. Change the provider

```terraform
terraform {
  required_providers {
    unifi = {
      source = "registry.terraform.io/oddparts/unifi"
    }
  }
}
```

```shell
tofu state replace-provider \
  registry.terraform.io/ubiquiti-community/unifi \
  registry.terraform.io/oddparts/unifi
tofu init -upgrade
```

Use the old address as `tofu state pull` shows it in `provider`. It starts with
`registry.opentofu.org` if `source` named no registry under OpenTofu.

### 4. Rewrite the configuration

Many arguments that `ubiquiti-community/unifi` groups in a nested attribute are
flat here, named after the group:

| Resource | Old | Here |
| --- | --- | --- |
| `unifi_radius_user`, `unifi_account` | `tunnel.type` | `tunnel_type` |
| `unifi_client_qos_rate` | `qos_rate.max_down` | `qos_rate_max_down` |
| `unifi_firewall_rule` | `source.address`, `destination.port` | `src_address`, `dst_port` |
| `unifi_firewall_rule` | `icmp.typename`, `state.new` | `icmp_typename`, `state_new` |
| `unifi_static_route` | `gateway.type` | `gateway_type` |
| `unifi_network` | `dhcp_server.dns.servers` | `dhcp_server.dns_servers` |
| `unifi_network` | `ipv6.interface_type`, `ipv6.ra.priority` | `ipv6_interface_type`, `ipv6_ra_priority` |
| `unifi_radius_profile` | `vlan.enabled` | `vlan_enabled` |
| `unifi_port_profile` | `dot1x.ctrl`, `stormctrl.bcast.rate` | `dot1x_ctrl`, `stormctrl_bcast_rate` |
| `unifi_site_to_site_vpn` | `ike.dh_group`, `esp.dh_group` | `ike_dh_group`, `esp_dh_group` |
| `unifi_vpn_server` | `openvpn.ca.crt` | `openvpn.ca_crt` |
| `unifi_wan` | `dhcpv6.pd.size`, `dslite.remote_host` | `dhcpv6.pd_size`, `wan_dslite_remote_host` |
| `unifi_wlan` | `wpa.mode`, `radius.profile_id`, `schedule.start.hour` | `wpa_mode`, `radius_profile_id`, `schedule.start_hour` |
| `unifi_setting` | `mgmt.ssh.username`, `mgmt.auto_upgrade.hour` | `mgmt.ssh_username`, `mgmt.auto_upgrade_hour` |
| `unifi_setting` | `syslog.netconsole.host`, `usg.tcp.close_timeout` | `syslog.netconsole_host`, `usg.tcp_close_timeout` |
| `unifi_setting` | `etherlighting.network_overrides.color` | `ether_lighting.network_overrides.raw_color_hex` |

Some settings have no counterpart here, and state drops them:

- `unifi_wan`: the PPPoE `username` and `password`, the third and fourth DNS
  servers and `interface_mtu`.
- `unifi_client`: `dev_id_override` and `fixed_ip_network_id`.
- `unifi_network`: `ipv6.setting_preference` and `upnp_lan_enabled`.
- `unifi_vpn_server`: `client_address`, `subnet_ipv6` and
  `wireguard.ip_version`.
- The write-only arguments `radius_secret_wo` and `snmp.password_wo` of
  `unifi_setting`, `wireguard.private_key_wo` of `unifi_vpn_server` and
  `preshared_key_wo` of `unifi_wireguard_peer`. Use the argument without
  `_wo`, which keeps the value in state.

The controller keeps what it has for these unless an update here replaces it.

### 5. Plan

Read `tofu plan` before applying. Two differences are expected:

- `unifi_network` with DHCP configured plans `setting_preference` from `auto`
  to `manual`.
- `unifi_site_to_site_vpn` with `ike_dh_group`, `ike_encryption` or `ike_hash`
  plans to set them. This provider reads them from other controller fields than
  `ubiquiti-community/unifi` does, so check the values before applying.

## Importing instead

### 1. Record what you manage

With the old provider still configured, back up the state and note the address
and ID of every UniFi resource. The list comes from the provider recorded for
each resource in the state, not from its address, and needs `jq`:

```shell
tofu state pull > before-move.tfstate
jq -r '.resources[]
  | select(.provider | test("/(ubiquiti-community|paultyng)/unifi\"]"))
  | ([.module, (select(.mode == "data") | "data"), .type, .name] | map(values) | join(".")) as $address
  | .instances[]
  | $address + (if has("index_key") then "[\(.index_key | tojson)]" else "" end)
' before-move.tfstate > unifi-resources.txt
cat unifi-resources.txt
tofu state show unifi_network.lan   # shows the id
```

For clients and devices, note the MAC address too.

### 2. Remove the resources from state

Check that `unifi-resources.txt` lists what you want to remove, and nothing else:

```shell
while IFS= read -r address; do
  tofu state rm "$address"
done < unifi-resources.txt
```

### 3. Change the provider

Set `source` as above, then:

```shell
tofu init -upgrade
```

Rewrite the configuration for the names and schema of this provider. Resources
of `paultyng/unifi` that are named differently:

| Old | Here |
| --- | --- |
| `unifi_user` | `unifi_client` |
| `unifi_user_group` | `unifi_client_qos_rate` |
| `unifi_setting_mgmt`, `unifi_setting_radius`, `unifi_setting_usg` | `unifi_setting` |
| `unifi_account` | `unifi_radius_user` |

Attributes differ too. For example, the flat `dhcp_*` arguments of
`paultyng/unifi`'s `unifi_network` are now inside `dhcp_server`, and `vlan_id`
is `vlan`.

### 4. Import

Add an `import` block for each resource and delete the old `resource` blocks you
want regenerated:

```terraform
import {
  to = unifi_network.lan
  id = "5dc28e5e9106d105bdc87217"
}
```

```shell
tofu plan -generate-config-out=generated.tf
```

Review `generated.tf`, adjust the configuration until the plan shows only
imports, then run `tofu apply`. A following `tofu plan` should show no changes.
See [Adopting an existing network](adopting-an-existing-network) for the ID
forms.

The same commands work with `terraform` in place of `tofu`.

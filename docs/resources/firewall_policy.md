---
page_title: Firewall Policy (Resource)
subcategory: ""
description: |-
  Manages a UniFi zone-based firewall policy (UniFi Network 8.x+). Zone-based firewall policies replace the legacy firewall rules and are displayed under Settings → Security → Firewall Policies in the UniFi UI.
---

# Firewall Policy (Resource)

Manages a UniFi zone-based firewall policy (UniFi Network 8.x+). Zone-based firewall policies replace the legacy firewall rules and are displayed under Settings → Security → Firewall Policies in the UniFi UI.

## Example Usage

```terraform
# Networks referenced by the zones and policies below.
resource "unifi_network" "lan" {
  name   = "LAN"
  subnet = "10.0.0.1/24"
  vlan   = 10

  dhcp_server = {
    enabled = true
    start   = "10.0.0.6"
    stop    = "10.0.0.254"
  }
}

resource "unifi_network" "dmz" {
  name   = "DMZ"
  subnet = "10.0.20.1/24"
  vlan   = 20

  dhcp_server = {
    enabled = true
    start   = "10.0.20.6"
    stop    = "10.0.20.254"
  }
}

resource "unifi_network" "iot" {
  name   = "IoT"
  subnet = "10.0.30.1/24"
  vlan   = 30

  dhcp_server = {
    enabled = true
    start   = "10.0.30.6"
    stop    = "10.0.30.254"
  }
}

# Zone-based firewall zones (UniFi OS 8.x+) grouping the networks above.
resource "unifi_firewall_zone" "lan" {
  name        = "LAN"
  network_ids = [unifi_network.lan.id]
}

resource "unifi_firewall_zone" "dmz" {
  name        = "DMZ"
  network_ids = [unifi_network.dmz.id]
}

resource "unifi_firewall_zone" "iot" {
  name        = "IoT"
  network_ids = [unifi_network.iot.id]
}

# Allow web traffic from the LAN zone to a web server in the DMZ on tcp/443.
# create_allow_respond lets UniFi auto-create the established/related return rule.
resource "unifi_firewall_policy" "lan_to_dmz_https" {
  name                 = "Allow LAN to DMZ HTTPS"
  action               = "ALLOW"
  protocol             = "tcp"
  logging              = true
  create_allow_respond = true

  source = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "NETWORK"
    network_ids     = [unifi_network.lan.id]
  }

  destination = {
    zone_id            = unifi_firewall_zone.dmz.id
    matching_target    = "IP"
    ips                = ["10.0.20.10"]
    port               = 443
    port_matching_type = "SPECIFIC"
  }
}

# Block all traffic from IoT devices to the LAN, with logging for visibility.
resource "unifi_firewall_policy" "block_iot_to_lan" {
  name        = "Block IoT to LAN"
  action      = "BLOCK"
  protocol    = "all"
  description = "Keep IoT devices isolated from trusted clients."
  logging     = true

  source = {
    zone_id         = unifi_firewall_zone.iot.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }
}

# Reject DNS (udp/53) from a specific IoT device to anywhere, forcing it to use
# the local resolver. REJECT sends an ICMP unreachable instead of silently dropping.
resource "unifi_firewall_policy" "iot_block_external_dns" {
  name     = "Reject IoT external DNS"
  action   = "REJECT"
  protocol = "udp"

  source = {
    zone_id         = unifi_firewall_zone.iot.id
    matching_target = "CLIENT"
    client_macs     = ["00:11:22:33:44:55"]
  }

  destination = {
    zone_id            = unifi_firewall_zone.iot.id
    matching_target    = "ANY"
    port               = 53
    port_matching_type = "SPECIFIC"
  }
}

# Allow internal ICMP (ping) between LAN and DMZ. For icmp/icmpv6 the controller
# rejects create_allow_respond = true, so add an explicit reverse policy if you
# need replies in the other direction.
resource "unifi_firewall_policy" "lan_dmz_ping" {
  name     = "Allow LAN to DMZ ping"
  action   = "ALLOW"
  protocol = "icmp"
  enabled  = true

  source = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = unifi_firewall_zone.dmz.id
    matching_target = "ANY"
  }
}

# Block access to specific web domains (FQDN matching) from the LAN zone.
resource "unifi_firewall_policy" "block_web_domains" {
  name     = "Block social media from LAN"
  action   = "BLOCK"
  protocol = "all"

  source = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "WEB"
    web_domains     = ["facebook.com", "tiktok.com"]
  }
}

# Block two devices by MAC address from anything outside.
data "unifi_firewall_zone" "external" {
  name = "External"
}

resource "unifi_firewall_policy" "block_cameras" {
  name   = "Block cameras to internet"
  action = "BLOCK"

  source = {
    zone_id         = unifi_firewall_zone.iot.id
    matching_target = "MAC"
    macs            = ["00:11:22:33:44:55", "00:11:22:33:44:66"]
  }

  destination = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "ANY"
  }
}

# Block traffic to a country.
resource "unifi_firewall_policy" "block_region" {
  name   = "Block a region"
  action = "BLOCK"

  source = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "REGION"
    regions         = ["NZ"]
  }
}

# Block traffic arriving from a country.
resource "unifi_firewall_policy" "block_source_region" {
  name   = "Block from a region"
  action = "BLOCK"

  source = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "REGION"
    regions         = ["NZ"]
  }

  destination = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }
}

# Block a list of domains kept in a firewall group.
resource "unifi_firewall_group" "blocked_domains" {
  name    = "Blocked domains"
  type    = "domain-group"
  members = ["example.com", "example.net"]
}

resource "unifi_firewall_policy" "block_domain_group" {
  name   = "Block listed domains"
  action = "BLOCK"

  source = {
    zone_id         = unifi_firewall_zone.lan.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "WEB"
    web_group_id    = unifi_firewall_group.blocked_domains.id
  }
}
```

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `action` (String) The action to take when the policy matches: `ALLOW`, `BLOCK`, or `REJECT`.
- `destination` (Attributes) The destination endpoint of the policy. (see [below for nested schema](#nestedatt--destination))
- `name` (String) The name of the firewall policy.
- `source` (Attributes) The source endpoint of the policy. (see [below for nested schema](#nestedatt--source))

### Optional

- `connection_state_type` (String) Connection-state matching mode: `ALL` (any state), `RESPOND_ONLY` (established/related returns), or `CUSTOM` (match the states listed in `connection_states`). Optional: if omitted the controller assigns it (defaults to `ALL`) and the provider round-trips the value so updates are accepted.
- `connection_states` (List of String) Connection states matched when `connection_state_type` is `CUSTOM` (`NEW`, `ESTABLISHED`, `RELATED`, `INVALID`). Optional: leave unset for `ALL`/`RESPOND_ONLY` and the controller manages it; the provider round-trips the value so a `CUSTOM` policy's states are not dropped on update (which the firmware rejects with HTTP 400).
- `create_allow_respond` (Boolean) When `true`, UniFi automatically creates a matching rule to allow established/related return traffic. Recommended for `ALLOW` policies. Defaults to `false`.
- `description` (String) A description for the policy.
- `enabled` (Boolean) Whether the policy is enabled. Defaults to `true`.
- `ip_version` (String) The IP version to match: `BOTH`, `IPV4`, or `IPV6`. Defaults to `IPV4`. Gates which `protocol` values are accepted at plan time: `BOTH` only accepts a protocol valid under both versions.
- `logging` (Boolean) Whether to log packets matching this policy. Defaults to `false`.
- `match_ip_sec_type` (String) Whether the policy matches IPsec traffic: `MATCH_IP_SEC` or `MATCH_NON_IP_SEC`.
- `protocol` (String) The protocol to match: `all`, `tcp`, `udp`, `tcp_udp`, `icmp`, or `icmpv6`, or an IANA protocol name/number. Defaults to `all`. Checked against `ip_version` at plan time: some names are IPv4-only (e.g. `icmp`) or IPv6-only (e.g. `icmpv6`), while `all`/`tcp`/`udp`/`tcp_udp` and most numbered protocols work under any `ip_version`. Numeric protocol numbers are accepted for every `ip_version` even where the equivalent name is gated — `58` (icmpv6's protocol number) is accepted under `IPV4`, where the name `icmpv6` is not. Note: for `icmp`/`icmpv6` policies the controller rejects `create_allow_respond = true` (`FirewallPolicyCreateRespondTrafficPolicyNotAllowed`) — keep it `false` and add an explicit reverse policy if you need the reply.
- `schedule` (Attributes) When the policy is in force. Omit it to leave the controller's schedule alone; a policy created without one is always in force. (see [below for nested schema](#nestedatt--schedule))
- `site` (String) The name of the UniFi site. Defaults to the site configured in the provider.
- `timeouts` (Attributes) (see [below for nested schema](#nestedatt--timeouts))

### Read-Only

- `cloud_template` (Attributes) The cloud template this policy was deployed from, as the controller records it. Read-only in this provider. (see [below for nested schema](#nestedatt--cloud_template))
- `hits` (Number) How many times the policy has matched, as the controller counts it. Read-only in this provider.
- `icmp_typename` (String) ICMP type matching mode. Managed by the UniFi controller; the provider round-trips it so updates are accepted.
- `icmp_v6_typename` (String) ICMPv6 type matching mode. Managed by the UniFi controller; the provider round-trips it so updates are accepted.
- `id` (String) The ID of the firewall policy.
- `index` (Number) The position of the policy in its zone pair, assigned by the controller. **Read-only:** a new policy goes to the end of its source and destination zone pair. Use `unifi_firewall_policy_order` to order policies. After a reorder the new value appears on the next refresh.
- `last_hit` (Number) When the policy last matched, as the controller records it. Read-only in this provider.
- `origin_id` (String) The ID of the object this policy originates from, as the controller records it. Read-only in this provider.
- `origin_type` (String) The kind of object this policy originates from. Read-only in this provider.

<a id="nestedatt--destination"></a>
### Nested Schema for `destination`

Required:

- `matching_target` (String) What to match: `ANY`, `NETWORK` (`network_ids`), `IP` (`ips` or `ip_group_id`), `REGION` (`regions`), or `WEB` (`web_domains` or `web_group_id`). The controller has other targets whose lists are read-only here or not covered. Changing it removes what the policy matched for the old target.
- `zone_id` (String) The ID of the firewall zone this endpoint belongs to. Use the `unifi_firewall_zone` data source to look up zone IDs by name.

Optional:

- `ip_group_id` (String) ID of a `unifi_firewall_group` (address-group type) to match. Used when `matching_target` is `IP` with `matching_target_type = OBJECT`.
- `ips` (List of String) List of IP addresses or CIDR ranges to match. Used when `matching_target` is `IP`.
- `match_opposite_ips` (Boolean) INVERT the IP match: the policy matches every address EXCEPT those in `ips` or `ip_group_id`. Meaningful only when `matching_target` is `IP`. Leave unset to keep whatever the controller holds -- setting it wrong reverses the rule rather than disabling it.
- `match_opposite_networks` (Boolean) INVERT the network match: the policy matches every network EXCEPT those in `network_ids`. Meaningful only when `matching_target` selects networks.
- `match_opposite_ports` (Boolean) INVERT the port match: the policy matches every port EXCEPT those in `port` or `port_group_id`. Meaningful only when `port_matching_type` selects specific ports.
- `network_ids` (List of String) List of UniFi network IDs to match. Used when `matching_target` is `NETWORK`.
- `port` (String) Port(s) to match when `port_matching_type` is `SPECIFIC`. A single port (`161`) or a comma-separated list of ports/ranges (`80,443`, `8000-8100`). Leave unset for no port match.
- `port_group_id` (String) ID of a `unifi_firewall_group` (port-group type) to match. Used when `port_matching_type` is `OBJECT`.
- `port_matching_type` (String) How to match ports: `ANY`, `SPECIFIC`, or `OBJECT` (port group).
- `regions` (List of String) List of countries to match, as two-letter codes such as `US`. Used when `matching_target` is `REGION`.
- `web_domains` (List of String) List of domains/FQDNs to match. Used when `matching_target` is `WEB`.
- `web_group_id` (String) ID of a `unifi_firewall_group` of type `domain-group` to match, instead of `web_domains`. Used when `matching_target` is `WEB`.
- `web_matching_type` (String) How the destination matches web traffic, for example `CUSTOM` for `web_domains`.

Read-Only:

- `iid` (String) The controller's `iid` the destination matches. Read-only in this provider.
- `match_opposite_iid` (Boolean) Whether the `iid` match is inverted. Read-only in this provider.
- `matching_target_type` (String) How the matching target is specified (`ANY`, `SPECIFIC`, `LIST`, `OBJECT`). Managed by the UniFi controller; the provider round-trips it so updates are accepted.


<a id="nestedatt--source"></a>
### Nested Schema for `source`

Required:

- `matching_target` (String) What to match: `ANY`, `NETWORK` (`network_ids`), `CLIENT` (`client_macs`), `IP` (`ips` or `ip_group_id`), `MAC` (`macs`), or `REGION` (`regions`). The controller has other targets whose lists are read-only here. Changing it removes what the policy matched for the old target.
- `zone_id` (String) The ID of the firewall zone this endpoint belongs to. Use the `unifi_firewall_zone` data source to look up zone IDs by name.

Optional:

- `client_macs` (List of String) List of client MAC addresses to match. Used when `matching_target` is `CLIENT`.
- `ip_group_id` (String) ID of a `unifi_firewall_group` (address-group type) to match. Used when `matching_target` is `IP` with `matching_target_type = OBJECT`.
- `ips` (List of String) List of IP addresses or CIDR ranges to match. Used when `matching_target` is `IP`.
- `macs` (List of String) List of MAC addresses to match. Used when `matching_target` is `MAC`.
- `match_mac` (Boolean) Match on the endpoint's MAC address rather than its network identity. Meaningful only when `matching_target` selects a client; an inversion or match flag with nothing to act on is reported as false by the controller.
- `match_opposite_ips` (Boolean) INVERT the IP match: the policy matches every address EXCEPT those in `ips` or `ip_group_id`. Meaningful only when `matching_target` is `IP`. Leave unset to keep whatever the controller holds -- setting it wrong reverses the rule rather than disabling it.
- `match_opposite_networks` (Boolean) INVERT the network match: the policy matches every network EXCEPT those in `network_ids`. Meaningful only when `matching_target` selects networks.
- `match_opposite_ports` (Boolean) INVERT the port match: the policy matches every port EXCEPT those in `port` or `port_group_id`. Meaningful only when `port_matching_type` selects specific ports.
- `network_ids` (List of String) List of UniFi network IDs to match. Used when `matching_target` is `NETWORK`.
- `port` (String) Port(s) to match when `port_matching_type` is `SPECIFIC`. A single port (`161`) or a comma-separated list of ports/ranges (`80,443`, `8000-8100`). Leave unset for no port match.
- `port_group_id` (String) ID of a `unifi_firewall_group` (port-group type) to match. Used when `port_matching_type` is `OBJECT`.
- `port_matching_type` (String) How to match ports: `ANY`, `SPECIFIC`, or `OBJECT` (port group).
- `regions` (List of String) List of countries to match, as two-letter codes such as `US`. Used when `matching_target` is `REGION`.

Read-Only:

- `iid` (String) The controller's `iid` the source matches. Read-only in this provider.
- `mac` (String) A client MAC address the source matches. Read-only in this provider.
- `mac_group_id` (String) The ID of a MAC address group the source matches. Read-only in this provider.
- `match_opposite_iid` (Boolean) Whether the `iid` match is inverted. Read-only in this provider.
- `matching_target_type` (String) How the matching target is specified (`ANY`, `SPECIFIC`, `LIST`, `OBJECT`). Managed by the UniFi controller; the provider round-trips it so updates are accepted.
- `radius_user_ids` (List of String) IDs of RADIUS users the source matches. Read-only in this provider.
- `ulp_user_group_ids` (List of String) The controller's `ulp_user_group_ids` the source matches. Read-only in this provider.
- `ulp_user_ids` (List of String) The controller's `ulp_user_ids` the source matches. Read-only in this provider.
- `wireguard_user_ids` (List of String) IDs of WireGuard peers the source matches. Read-only in this provider.


<a id="nestedatt--schedule"></a>
### Nested Schema for `schedule`

Optional:

- `date` (String) The single date a `ONE_TIME_ONLY` schedule runs on.
- `date_end` (String) Last date an `EVERY_DAY` or `EVERY_WEEK` schedule is in force.
- `date_start` (String) First date an `EVERY_DAY` or `EVERY_WEEK` schedule is in force.
- `mode` (String) How the schedule repeats. `ALWAYS` is always in force. `CUSTOM` is passed to the controller as is.
- `repeat_on_days` (List of String) Days an `EVERY_WEEK` schedule runs on, as `mon` through `sun`.
- `time_all_day` (Boolean) Whether the schedule covers the whole day rather than a time range. `false` when unset beside `time_range_start`.
- `time_range_end` (String) End of the daily time range, as `HH:MM`.
- `time_range_start` (String) Start of the daily time range, as `HH:MM`.


<a id="nestedatt--timeouts"></a>
### Nested Schema for `timeouts`

Optional:

- `create` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).
- `delete` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours). Setting a timeout for a Delete operation is only applicable if changes are saved into state before the destroy operation occurs.
- `read` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours). Read operations occur during any refresh or planning operation when refresh is enabled.
- `update` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).


<a id="nestedatt--cloud_template"></a>
### Nested Schema for `cloud_template`

Read-Only:

- `allow_overrides` (Boolean) Whether the template allows local overrides.
- `config_id` (String) The template configuration ID.
- `detached` (Boolean) Whether the object is detached from the template.
- `orchestration_id` (String) The orchestration ID.
- `order` (Number) The template order.
- `organization_id` (String) The organization ID.
- `revision_id` (String) The template revision ID.
- `template_id` (String) The template ID.

## Import

Import is supported using the following syntax:

The [`terraform import` command](https://developer.hashicorp.com/terraform/cli/commands/import) can be used, for example:

```shell
# Firewall policies can be imported using the policy ID, or site:id for a non-default site.
terraform import unifi_firewall_policy.lan_to_dmz_https 6512a1f04ee8cb0f1f4a9876

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_firewall_policy.lan_to_dmz_https default:6512a1f04ee8cb0f1f4a9876
```

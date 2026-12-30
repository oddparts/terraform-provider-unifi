---
page_title: "Upgrading to UniFi Network 11"
subcategory: ""
description: |-
  Carry Terraform or OpenTofu state across a controller upgrade to UniFi Network 11, which gives every object a new ID.
---

# Upgrading to UniFi Network 11

UniFi Network 11 gives every object a new ID, so the IDs in your state no longer
match after the controller is upgraded. The provider finds most objects again on
the next refresh.

Network 11 runs on UniFi OS only.

## Before upgrading the controller

1. Upgrade the provider to its latest version and get an empty plan on your current
   controller.

   ```shell
   tofu init -upgrade
   tofu plan
   ```

2. Back up the controller, and the state:

   ```shell
   tofu state pull > before-network-11.tfstate
   ```

3. Remove resources Network 11 no longer has from your configuration, or plan to
   replace them: `unifi_firewall_rule` (use `unifi_firewall_policy`),
   `unifi_wlan_group` (use `unifi_ap_group` with `unifi_wlan`'s `ap_group_ids`),
   `unifi_dpi_app` and `unifi_dpi_group` (no replacement). On Network 11 their
   state is dropped on refresh with a warning, and a plan that still declares
   them fails.

4. Replace IDs written literally in your configuration with references or data
   sources. They change with the upgrade.

5. If you use `unifi_firewall_policy`, run `tofu apply -refresh-only` with the
   upgraded provider. It records the names of the zones each policy refers to.
   Network 11 does not map the old zone IDs, so without the names a policy
   between zones that no `unifi_firewall_zone` resource manages has to be
   imported again.

## After upgrading the controller

Record the new IDs:

```shell
tofu apply -refresh-only
```

Each resource moves to its new ID at the same address. Networks, WLANs, port
profiles, client QoS rates and WireGuard servers are found by their old ID, which
the controller still answers. Devices and power supervisors are found by MAC
address, firewall zones and AP groups by name, DNS records by name and type,
sites by short name, and WireGuard peers by public key. Firewall policies are
found by name, action, zones and what they match, such as protocol, addresses and
ports. A `unifi_firewall_policy_order` follows the zones and policies it refers
to. If it lists a policy that no `unifi_firewall_policy` resource manages, import
the order again. If two objects match, the refresh stops instead of guessing.

Then run `tofu plan` and read it before applying.

## Stale Pre-Network-11 ID

An object the provider cannot find again stops the refresh with an error titled
`Stale Pre-Network-11 ID`. The provider does not drop it from state, because the
next apply would create a duplicate.

For each one, find its new ID on the controller, then:

```shell
tofu state rm unifi_firewall_policy.example
tofu import unifi_firewall_policy.example default:<new-id>
```

An order is imported by its zones, as
`default:<source-zone-id>:<destination-zone-id>`.

`default` is the site name. If the object really was deleted, run only the first
command and let the next apply create it.

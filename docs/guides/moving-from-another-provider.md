---
page_title: "Moving from ubiquiti-community/unifi or paultyng/unifi"
subcategory: ""
description: |-
  Change provider source by removing resources from state and importing them again, leaving the controller untouched.
---

# Moving from ubiquiti-community/unifi or paultyng/unifi

The schemas differ, so changing the provider address in state is not enough.
State written by recent `ubiquiti-community/unifi` releases, such as 0.70.2,
fails to plan with
`Resource instance managed by newer provider version`. Instead, remove the UniFi
resources from state and import them again. Neither step changes the controller.

## 1. Record what you manage

With the old provider still configured, back up the state and note the address
and ID of every UniFi resource:

```shell
tofu state pull > before-move.tfstate
tofu state list | grep -E '(^|\.)unifi_'
tofu state show unifi_network.lan   # shows the id
```

For clients and devices, note the MAC address too.

## 2. Remove the resources from state

```shell
tofu state list | grep -E '(^|\.)unifi_' | while IFS= read -r address; do
  tofu state rm "$address"
done
```

## 3. Change the provider

```terraform
terraform {
  required_providers {
    unifi = {
      source  = "registry.terraform.io/oddparts/unifi"
      version = ">= 0.118.3"
    }
  }
}
```

```shell
tofu init -upgrade
```

Rewrite the configuration for the names and schema of this provider. Resources
that are named differently:

| Old | Here |
| --- | --- |
| `unifi_user` | `unifi_client` |
| `unifi_user_group` | `unifi_client_qos_rate` |
| `unifi_setting_mgmt`, `unifi_setting_radius`, `unifi_setting_usg` | `unifi_setting` |
| `unifi_content_filter` | `unifi_content_filtering` |
| `unifi_account` | `unifi_radius_user` |

This provider has no `unifi_device_port` (use `port_override` on
`unifi_device`), `unifi_qos_rule`, `unifi_traffic_matching_list` or
`unifi_wan_sla` resource, and no `unifi_teleport` data source.

Attributes differ too. For example, the flat `dhcp_*` arguments of
`paultyng/unifi`'s `unifi_network` are now inside `dhcp_server`, and `vlan_id`
is `vlan`.

## 4. Import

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

---
page_title: "Adopting an existing network"
subcategory: ""
description: |-
  Bring networks, WLANs and other objects that already exist on a controller under management without changing them.
---

# Adopting an existing network

Importing puts an object that already exists into state. Nothing on the
controller changes until you apply a plan that says it will, so read each plan
before applying it.

[ubitofu](https://github.com/oddparts/ubitofu) does the whole of this for you: it
finds every object on the controller and writes its `resource` and `import`
blocks. Its [adoption guide](https://github.com/oddparts/ubitofu/blob/main/docs/adopting.md)
also covers a key that cannot write, backups and how to back out. This page is
for importing by hand.

Configure the provider first. The commands below read the controller address and
credentials from `UNIFI_API` and `UNIFI_API_KEY` (or `UNIFI_USERNAME` and
`UNIFI_PASSWORD`).

```terraform
terraform {
  required_providers {
    unifi = {
      source  = "registry.terraform.io/oddparts/unifi"
      version = ">= 0.118.3"
    }
  }
}

provider "unifi" {}
```

## Discover objects with Terraform 1.14 or later

Resources with a list resource can be found and turned into configuration in one
step. OpenTofu does not support list resources. Put the queries in a file ending
in `.tfquery.hcl`:

```terraform
list "unifi_network" "all" {
  provider         = unifi
  include_resource = true
}
```

```shell
terraform init
terraform query -generate-config-out=generated.tf
```

`generated.tf` then holds a `resource` block and an `import` block for each
object found. Rename the resources as you like, then run `terraform plan`. It
should report imports and no changes.

## Import by ID, name or MAC address

This works with OpenTofu and with Terraform 1.5 or later. Write an `import`
block for each object:

```terraform
import {
  to = unifi_network.lan
  id = "name=LAN"
}
```

```shell
tofu init
tofu plan -generate-config-out=generated.tf
tofu apply
```

`tofu plan` writes `generated.tf`, and `tofu apply` performs the import. Run
`tofu plan` once more: it should show no changes.

The ID each resource accepts is listed under Import on its page. In short:

- `id`, or `site:id` for a site other than the provider's, works for most
  resources.
- `unifi_network`, `unifi_wan`, `unifi_wlan`, `unifi_firewall_zone` and
  `unifi_site` also accept `name=...`.
- `unifi_device` and `unifi_client` accept a MAC address.
- `unifi_setting` takes a site name, and manages only the sections your
  configuration declares.

## Check before you apply

- Controllers do not return every secret. Set passwords and keys in your
  configuration and read the plan for them.
- Deleting an imported resource from the configuration destroys the object on
  the controller. To stop managing it and keep it, run
  `tofu state rm <address>`. An imported `unifi_wan` is never deleted: destroying
  it only removes it from state.

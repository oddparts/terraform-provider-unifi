data "unifi_port_profile" "disabled" {
  # look up the built-in disabled port profile
  name = "Disabled"
}

resource "unifi_network" "management" {
  name   = "management"
  subnet = "10.0.10.1/24"
  vlan   = 10
}

resource "unifi_network" "servers" {
  name   = "servers"
  subnet = "10.0.20.1/24"
  vlan   = 20
}

resource "unifi_port_profile" "poe" {
  name    = "poe"
  forward = "customize"

  native_networkconf_id = unifi_network.management.id
  tagged_networkconf_ids = [
    unifi_network.servers.id,
  ]

  poe_mode = "auto"
}

resource "unifi_device" "us_24_poe" {
  # optionally specify MAC address to skip manually importing
  # manual import is the safest way to add a device
  mac = "01:23:45:67:89:AB"

  name = "Switch with POE"

  port_override {
    index           = 1
    name            = "port w/ poe"
    port_profile_id = unifi_port_profile.poe.id
    poe_mode        = "auto" # auto, pasv24, passthrough, off
  }

  port_override {
    index           = 2
    name            = "disabled"
    port_profile_id = data.unifi_port_profile.disabled.id
  }

  # Link aggregation: port 11 is the aggregate lead, bonding member port 12.
  port_override {
    index             = 11
    op_mode           = "aggregate" # switch, mirror, aggregate
    aggregate_members = [12]
  }
}

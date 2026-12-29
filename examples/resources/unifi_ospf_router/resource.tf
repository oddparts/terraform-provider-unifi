resource "unifi_network" "ospf" {
  name   = "ospf"
  subnet = "192.168.77.1/24"
  vlan   = 77
}

resource "unifi_ospf_router" "example" {
  router_id              = "192.168.77.1"
  announce_default_route = false

  areas = [{
    area_id     = "0.0.0.0"
    name        = "backbone"
    area_type   = "normal"
    network_ids = [unifi_network.ospf.id]
  }]
}

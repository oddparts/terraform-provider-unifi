resource "unifi_network" "kids" {
  name   = "kids"
  subnet = "192.168.79.1/24"
  vlan   = 79
}

resource "unifi_content_filtering" "example" {
  name        = "kids"
  categories  = ["ADULT"]
  network_ids = [unifi_network.kids.id]
  block_list  = ["example.com"]

  schedule = {
    mode = "ALWAYS"
  }
}

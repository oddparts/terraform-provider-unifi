resource "unifi_network" "cameras" {
  name   = "Cameras"
  subnet = "10.0.50.1/24"
  vlan   = 50
}

# Let cameras reach the recorder, and nothing else among the servers. The
# indexes put the first rule ahead of the second.
resource "unifi_acl_rule" "recorder" {
  name       = "Cameras to recorder"
  type       = "IPV4"
  action     = "ALLOW"
  rule_index = 10
  protocol   = "TCP"

  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.cameras.id]
  }

  destination = {
    type  = "IP_OR_SUBNET"
    ips   = ["10.0.10.20"]
    ports = [554, 7441]
  }
}

resource "unifi_acl_rule" "cameras" {
  name       = "Cameras to servers"
  type       = "IPV4"
  action     = "BLOCK"
  rule_index = 11

  source = {
    type        = "NETWORK"
    network_ids = [unifi_network.cameras.id]
  }

  destination = {
    type = "IP_OR_SUBNET"
    ips  = ["10.0.10.0/24"]
  }
}

# Keep two devices on one network apart, on one switch.
resource "unifi_acl_rule" "isolate" {
  name               = "Isolate the doorbell"
  type               = "MAC"
  action             = "BLOCK"
  network_id         = unifi_network.cameras.id
  specific_enforcers = ["00:00:5e:00:53:10"]

  source = {
    type        = "CLIENT_MAC"
    client_macs = ["00:00:5e:00:53:01"]
  }

  destination = {
    type        = "CLIENT_MAC"
    client_macs = ["00:00:5e:00:53:02"]
  }
}

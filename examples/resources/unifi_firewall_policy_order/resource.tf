data "unifi_firewall_zone" "internal" {
  name = "Internal"
}

data "unifi_firewall_zone" "external" {
  name = "External"
}

resource "unifi_firewall_policy" "allow_updates" {
  name   = "Allow updates"
  action = "ALLOW"

  source = {
    zone_id         = data.unifi_firewall_zone.internal.id
    matching_target = "ANY"
  }

  destination = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "WEB"
    web_domains     = ["updates.example.com"]
  }
}

resource "unifi_firewall_policy" "block_cameras" {
  name   = "Block cameras"
  action = "BLOCK"

  source = {
    zone_id         = data.unifi_firewall_zone.internal.id
    matching_target = "MAC"
    macs            = ["00:11:22:33:44:55"]
  }

  destination = {
    zone_id         = data.unifi_firewall_zone.external.id
    matching_target = "ANY"
  }
}

# Cameras may fetch updates and reach nothing else. No depends_on is needed
# between the policies.
resource "unifi_firewall_policy_order" "internal_to_external" {
  source_zone_id      = data.unifi_firewall_zone.internal.id
  destination_zone_id = data.unifi_firewall_zone.external.id

  before_predefined_ids = [
    unifi_firewall_policy.allow_updates.id,
    unifi_firewall_policy.block_cameras.id,
  ]
}

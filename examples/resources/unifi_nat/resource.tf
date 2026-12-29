variable "wan_network_id" {
  type        = string
  description = "ID of the WAN, for example unifi_wan.primary.id."
}

# Masquerade traffic leaving the WAN behind the WAN's own address.
resource "unifi_nat" "masquerade" {
  description   = "masquerade"
  type          = "MASQUERADE"
  out_interface = var.wan_network_id
  protocol      = "all"

  # Set an index on every rule; no two rules on a site may share one.
  rule_index = 4242

  source_filter = {
    filter_type = "NONE"
  }

  destination_filter = {
    filter_type = "NONE"
  }
}

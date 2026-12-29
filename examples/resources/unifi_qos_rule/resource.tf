resource "unifi_network" "guest" {
  name   = "Guest"
  subnet = "10.0.40.1/24"
  vlan   = 40
}

# Hold guests to 20 Mbps down and 5 Mbps up during office hours.
resource "unifi_qos_rule" "guest_limit" {
  name                = "Limit guests"
  objective           = "LIMIT"
  download_limit_kbps = 20000
  upload_limit_kbps   = 5000

  source = {
    matching_target = "NETWORK"
    network_ids     = [unifi_network.guest.id]
  }

  destination = {
    matching_target = "ANY"
  }

  schedule = {
    mode             = "EVERY_WEEK"
    repeat_on_days   = ["mon", "tue", "wed", "thu", "fri"]
    time_range_start = "08:00"
    time_range_end   = "18:00"
  }
}

# Put traffic to a phone provider ahead of the rest. depends_on creates this
# rule second, which places it after the limit above.
resource "unifi_qos_rule" "voice_first" {
  name      = "Prioritize voice"
  objective = "PRIORITIZE"

  source = {
    matching_target = "ANY"
  }

  destination = {
    matching_target = "IP"
    ips             = ["203.0.113.0/24"]
    port            = "5060,10000-20000"
  }

  depends_on = [unifi_qos_rule.guest_limit]
}

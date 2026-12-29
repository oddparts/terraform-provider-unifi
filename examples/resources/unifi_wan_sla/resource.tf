# Call the WAN down when two of these three monitors fail.
resource "unifi_wan_sla" "fiber" {
  name                   = "Fiber"
  monitor_health_type    = "CUSTOM"
  monitor_down_threshold = 2

  monitors = [
    {
      type        = "ICMP"
      target      = "192.0.2.1"
      interval    = 10
      time_period = 60

      alert = {
        threshold_policy  = "any"
        latency_threshold = 150
        loss_threshold    = 5
      }
    },
    {
      type        = "ICMP"
      target      = "www.example.com"
      interval    = 10
      time_period = 60

      alert = {
        threshold_policy = "loss-or-all-others"
        jitter_threshold = 30
        loss_threshold   = 10
      }
    },
    {
      type        = "DNS"
      target      = "198.51.100.53"
      domain      = "example.com"
      interval    = 30
      time_period = 120

      alert = {
        threshold_policy = "any"
        loss_threshold   = 20
      }
    },
  ]
}

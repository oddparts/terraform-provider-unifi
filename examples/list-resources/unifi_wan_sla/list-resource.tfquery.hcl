# List all WAN SLA profiles in the default site
list "unifi_wan_sla" "all" {
  provider = unifi
}

# List the profiles of another site that need every monitor to fail
list "unifi_wan_sla" "all_must_fail" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "monitor_health_type"
      value = "ALL"
    }
  }
}

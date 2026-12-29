# List all NAT rules in the default site
list "unifi_nat" "all" {
  provider = unifi
}

# List NAT rules in a specific site, filtered by type
list "unifi_nat" "filtered" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "type"
      value = "MASQUERADE"
    }
  }
}

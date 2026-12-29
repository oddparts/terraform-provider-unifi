# List the policy order of every zone pair that has user-defined policies
list "unifi_firewall_policy_order" "all" {
  provider = unifi
}

# List the policy orders of a specific site
list "unifi_firewall_policy_order" "site_orders" {
  provider = unifi

  config {
    site = "my-site"
  }
}

# List the policy orders for traffic from one zone
list "unifi_firewall_policy_order" "from_zone" {
  provider = unifi

  config {
    filter {
      name  = "source_zone_id"
      value = "6512a1f04ee8cb0f1f4a9876"
    }
  }
}

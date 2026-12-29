# List all hotspot packages in the default site
list "unifi_hotspot_package" "all" {
  provider = unifi
}

# List hotspot packages in a specific site, filtered by name
list "unifi_hotspot_package" "filtered" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "name"
      value = "One day"
    }
  }
}

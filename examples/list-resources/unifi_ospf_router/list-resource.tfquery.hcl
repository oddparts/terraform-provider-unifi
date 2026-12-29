# List all OSPF routers in the default site
list "unifi_ospf_router" "all" {
  provider = unifi
}

# List OSPF routers in a specific site, filtered by enabled
list "unifi_ospf_router" "filtered" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "enabled"
      value = "true"
    }
  }
}

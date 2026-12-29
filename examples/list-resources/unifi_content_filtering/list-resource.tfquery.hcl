# List all content filtering rules in the default site
list "unifi_content_filtering" "all" {
  provider = unifi
}

# List content filtering rules in a specific site, filtered by name
list "unifi_content_filtering" "filtered" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "name"
      value = "family"
    }
  }
}

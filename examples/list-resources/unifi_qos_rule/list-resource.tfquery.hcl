# List all QoS rules in the default site
list "unifi_qos_rule" "all" {
  provider = unifi
}

# List the enabled QoS rules of another site
list "unifi_qos_rule" "enabled" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "enabled"
      value = "true"
    }
  }
}

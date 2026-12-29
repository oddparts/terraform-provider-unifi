# List all ACL rules in the default site
list "unifi_acl_rule" "all" {
  provider = unifi
}

# List the blocking ACL rules of another site
list "unifi_acl_rule" "blocking" {
  provider = unifi

  config {
    site = "my-site"

    filter {
      name  = "action"
      value = "BLOCK"
    }
  }
}

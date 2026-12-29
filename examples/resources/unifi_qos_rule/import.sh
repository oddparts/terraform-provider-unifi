# QoS rules can be imported using the ID.
terraform import unifi_qos_rule.guest_limit 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_qos_rule.guest_limit my-site:5f3e9b2c4ee8cb0f1f4a1234

# Dynamic DNS entries can be imported using the ID.
terraform import unifi_dynamic_dns.test 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_dynamic_dns.test my-site:5f3e9b2c4ee8cb0f1f4a1234

# Firewall groups can be imported using the ID.
terraform import unifi_firewall_group.web_ports 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_firewall_group.web_ports my-site:5f3e9b2c4ee8cb0f1f4a1234

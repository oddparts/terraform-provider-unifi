# The BGP configuration can be imported using the ID.
terraform import unifi_bgp.structured 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_bgp.structured my-site:5f3e9b2c4ee8cb0f1f4a1234

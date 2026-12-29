# Static routes can be imported using the ID.
terraform import unifi_static_route.nexthop 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_static_route.nexthop my-site:5f3e9b2c4ee8cb0f1f4a1234

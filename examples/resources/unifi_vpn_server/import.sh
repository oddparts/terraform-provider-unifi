# VPN servers can be imported by their network ID:
terraform import unifi_vpn_server.wireguard 5f3e1c2b9a8d7e6f5a4b3c2d

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_vpn_server.wireguard my-site:5f3e1c2b9a8d7e6f5a4b3c2d

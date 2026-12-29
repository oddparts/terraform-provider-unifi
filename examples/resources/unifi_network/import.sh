# import by ID from provider configured site
terraform import unifi_network.vlan 5dc28e5e9106d105bdc87217

# import from another site
terraform import unifi_network.vlan bfa2l6i7:5dc28e5e9106d105bdc87217

# import network by name
terraform import unifi_network.vlan name=LAN

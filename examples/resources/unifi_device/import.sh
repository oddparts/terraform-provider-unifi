# Devices can be imported by MAC address, which survives the ID change of an
# upgrade to UniFi Network 11.
terraform import unifi_device.us_24_poe 01:23:45:67:89:ab

# Or by the controller-assigned ID.
terraform import unifi_device.us_24_poe 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix either form with the site name and a colon.
terraform import unifi_device.us_24_poe my-site:01:23:45:67:89:ab

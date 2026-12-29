# Clients can be imported by MAC address, looked up in the provider's site.
# "site:MAC" is not accepted.
terraform import unifi_client.test 01:23:45:67:89:ab

# Or by the controller-assigned ID, with "site:" for a non-default site.
terraform import unifi_client.test 5f3e9b2c4ee8cb0f1f4a1234
terraform import unifi_client.test my-site:5f3e9b2c4ee8cb0f1f4a1234

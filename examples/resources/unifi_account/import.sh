# Accounts can be imported using the ID.
# unifi_account is deprecated: use unifi_radius_user for new configuration.
terraform import unifi_account.example 5f3e9b2c4ee8cb0f1f4a1234

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_account.example my-site:5f3e9b2c4ee8cb0f1f4a1234

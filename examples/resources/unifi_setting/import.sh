# unifi_setting is imported from the provider's configured site; the ID does not
# select another one. Set `site` on the provider to import a different site.
# No section is read into state until your configuration declares it.
terraform import unifi_setting.mgmt_only default

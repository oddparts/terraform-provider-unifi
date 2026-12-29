# The order between two zones can be imported using source_zone_id:destination_zone_id.
# It lists every policy between them that is not predefined.
terraform import unifi_firewall_policy_order.internal_to_external 6512a1f04ee8cb0f1f4a9876:6512a1f04ee8cb0f1f4a9877

# For a non-default site, prefix the ID with the site name and a colon.
terraform import unifi_firewall_policy_order.internal_to_external branch:6512a1f04ee8cb0f1f4a9876:6512a1f04ee8cb0f1f4a9877

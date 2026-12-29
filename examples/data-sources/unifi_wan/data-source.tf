# Look up the primary uplink by its network group.
data "unifi_wan" "primary" {
  networkgroup = "WAN"
}

# Or by name.
data "unifi_wan" "backup" {
  name = "Internet 2"
}

output "primary_wan_id" {
  value = data.unifi_wan.primary.id
}

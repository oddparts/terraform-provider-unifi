# Look up an IP address or port list by name, to use in a firewall rule or policy.
data "unifi_firewall_group" "web" {
  name = "web ports"
}

output "web_ports" {
  value = data.unifi_firewall_group.web.members
}

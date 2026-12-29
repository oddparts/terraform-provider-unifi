# Look up a VPN server by name. The block of its type is set; the others are null.
data "unifi_vpn_server" "remote" {
  name = "remote access"
}

output "wireguard_server_public_key" {
  value = try(data.unifi_vpn_server.remote.wireguard.public_key, null)
}

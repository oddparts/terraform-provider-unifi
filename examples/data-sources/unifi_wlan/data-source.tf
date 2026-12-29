# Look up a WiFi network by SSID. The passphrase is not returned.
data "unifi_wlan" "home" {
  name = "home"
}

output "home_network_id" {
  value = data.unifi_wlan.home.network_id
}

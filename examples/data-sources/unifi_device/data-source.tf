# Look up a device the controller knows, by MAC address, name or ID.
data "unifi_device" "switch" {
  mac = "01:23:45:67:89:ab"
}

data "unifi_device" "gateway" {
  name = "gateway"
}

output "switch_ip" {
  value = data.unifi_device.switch.ip
}

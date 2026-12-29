# Reboot whatever PoE port 3 powers, such as a hung access point or camera.
action "unifi_port_power_cycle" "camera" {
  config {
    device_mac  = "01:23:45:67:89:ab"
    port_number = 3
  }
}

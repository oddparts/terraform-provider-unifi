# Flash a device's LED to find it, and stop again with enabled = false.
action "unifi_device_locate" "find_switch" {
  config {
    device_mac = "01:23:45:67:89:ab"
    enabled    = true
  }
}

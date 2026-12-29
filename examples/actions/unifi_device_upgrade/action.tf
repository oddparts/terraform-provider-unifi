# Install the firmware the controller offers the device.
action "unifi_device_upgrade" "offered" {
  config {
    device_mac = "01:23:45:67:89:ab"
  }
}

# Or install a particular image.
action "unifi_device_upgrade" "image" {
  config {
    device_mac = "01:23:45:67:89:ab"
    url        = "https://example.com/firmware.bin"
  }
}

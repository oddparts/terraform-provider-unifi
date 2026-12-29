# Restart a device, for example with
#   terraform apply -invoke=action.unifi_device_restart.switch
action "unifi_device_restart" "switch" {
  config {
    device_mac = "01:23:45:67:89:ab"
  }
}

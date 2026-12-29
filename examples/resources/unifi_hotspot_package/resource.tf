# A free trial: the guest portal offers 60 minutes at no charge.
resource "unifi_hotspot_package" "trial" {
  name                   = "trial"
  trial_duration_minutes = 60
}

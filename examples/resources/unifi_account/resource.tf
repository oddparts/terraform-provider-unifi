# unifi_account is deprecated and will be removed: use unifi_radius_user.
variable "account_password" {
  type      = string
  sensitive = true
}

resource "unifi_account" "example" {
  name     = "alice"
  password = var.account_password
}

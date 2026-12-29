variable "username" {
}

variable "password" {
}

variable "api_url" {
}

variable "api_key" {
  default   = null
  sensitive = true
}

variable "insecure" {
  default = false
}
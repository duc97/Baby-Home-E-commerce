variable "name" {
  description = "Instance and Tailscale host name."
  type        = string
}

variable "vpc_id" {
  description = "VPC ID."
  type        = string
}

variable "vpc_cidr" {
  description = "VPC CIDR advertised to the tailnet."
  type        = string
}

variable "subnet_id" {
  description = "Private subnet for the router."
  type        = string
}

variable "auth_key_parameter_name" {
  description = "SSM parameter (SecureString) that holds the Tailscale auth key; created by the operator, never by Terraform."
  type        = string
}

variable "instance_type" {
  description = "Instance type (arm64)."
  type        = string
  default     = "t4g.nano"
  nullable    = false
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary of the instance role."
  type        = string
}

variable "kms_key_arn" {
  description = "KMS key for the root volume and for reading the SecureString parameter."
  type        = string
}

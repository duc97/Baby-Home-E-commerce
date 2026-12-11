variable "name" {
  description = "Name prefix, for example nhabe-prod."
  type        = string
}

variable "cidr" {
  description = "VPC CIDR."
  type        = string

  validation {
    condition     = can(cidrhost(var.cidr, 0))
    error_message = "cidr must be a valid IPv4 CIDR."
  }
}

variable "azs" {
  description = "Availability Zones, in a fixed order. Subnet lists below follow this order; outputs are keyed by AZ name."
  type        = list(string)
}

variable "private_subnets" {
  description = "One private (workload) CIDR per AZ."
  type        = list(string)
}

variable "data_subnets" {
  description = "One data (database) CIDR per AZ; no route to the Internet."
  type        = list(string)
}

variable "public_subnets" {
  description = "One public CIDR per AZ (NAT gateways only)."
  type        = list(string)
}

variable "nat_per_az" {
  description = "true: one NAT gateway per AZ (prod). false: a single NAT gateway (cheaper, nonprod)."
  type        = bool
  default     = true
  nullable    = false
}

variable "flow_log_destination_arn" {
  description = "S3 bucket ARN for VPC Flow Logs (log-archive account). null disables flow logs."
  type        = string
  default     = null
}

variable "cluster_name" {
  description = "EKS cluster name, used for subnet discovery tags."
  type        = string
}

variable "name" {
  description = "Cluster name."
  type        = string
}

variable "kubernetes_version" {
  description = "Kubernetes minor version, for example 1.33. Upgrade one minor at a time: nonprod first."
  type        = string
}

variable "upgrade_support_type" {
  description = "STANDARD or EXTENDED support. No default on purpose: a new cluster defaults to EXTENDED, which costs six times more."
  type        = string

  validation {
    condition     = contains(["STANDARD", "EXTENDED"], var.upgrade_support_type)
    error_message = "upgrade_support_type must be STANDARD or EXTENDED."
  }
}

variable "vpc_id" {
  description = "VPC ID."
  type        = string
}

variable "subnet_ids" {
  description = "Private subnet IDs for the control plane ENIs (one per AZ)."
  type        = list(string)
}

variable "kms_key_arn" {
  description = "KMS key for envelope encryption of Kubernetes API objects."
  type        = string
}

variable "admin_access_entries" {
  description = "Principals with cluster-admin through EKS access entries, keyed by a short name (for example the Identity Center admin role)."
  type = map(object({
    principal_arn = string
    policy_arn    = optional(string, "arn:aws:eks::aws:cluster-access-policy/AmazonEKSClusterAdminPolicy")
  }))
  default  = {}
  nullable = false
}

variable "api_access_security_group_ids" {
  description = "Security groups allowed to reach the private API endpoint on 443 (for example the Tailscale router)."
  type        = map(string)
  default     = {}
  nullable    = false
}

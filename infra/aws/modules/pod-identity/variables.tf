variable "cluster_name" {
  description = "Cluster name."
  type        = string
}

variable "roles" {
  description = "Workload roles keyed by name; each gets one Pod Identity association."
  type = map(object({
    namespace       = string
    service_account = string
    policy_json     = string
  }))
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary attached to every role."
  type        = string
}

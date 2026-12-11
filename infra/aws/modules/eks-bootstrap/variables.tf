variable "cluster_name" {
  description = "Cluster name."
  type        = string
}

variable "cluster_endpoint" {
  description = "Private API endpoint URL; Cilium needs the host because there is no kube-proxy."
  type        = string
}

variable "cilium_version" {
  description = "Cilium Helm chart version (pinned in env.hcl)."
  type        = string
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary of the cilium-operator role."
  type        = string
}

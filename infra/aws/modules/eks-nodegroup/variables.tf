variable "cluster_name" {
  description = "Cluster the node groups join."
  type        = string
}

variable "groups" {
  description = "Managed node groups keyed by AZ name; each lives in exactly one subnet so rollouts go AZ by AZ."
  type = map(object({
    subnet_id      = string
    instance_types = optional(list(string), ["m7i.xlarge"])
    desired_size   = optional(number, 1)
    min_size       = optional(number, 1)
    max_size       = optional(number, 2)
    disk_gb        = optional(number, 100)
    max_pods       = optional(number, 58)
    labels         = optional(map(string), {})
  }))
}

variable "security_group_ids" {
  description = "Security groups attached to every node (cluster node SG and the EKS primary SG)."
  type        = list(string)
}

variable "kms_key_arn" {
  description = "Customer key for the node root volumes. null uses the AWS managed EBS key: a customer key needs the Auto Scaling service-linked role in its key policy, which exists only after the first node group."
  type        = string
  default     = null
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary of the node role."
  type        = string
}

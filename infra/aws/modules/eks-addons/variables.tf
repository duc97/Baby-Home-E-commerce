variable "cluster_name" {
  description = "Cluster name."
  type        = string
}

variable "addon_versions" {
  description = "Add-on versions by add-on name (coredns, eks-pod-identity-agent, aws-ebs-csi-driver). Pin them in env.hcl after reading `aws eks describe-addon-versions`; null takes the default version."
  type        = map(string)
  default     = {}
  nullable    = false
}

variable "permissions_boundary_arn" {
  description = "Permissions boundary of the EBS CSI role."
  type        = string
}

variable "ebs_kms_key_arn" {
  description = "KMS key used by encrypted EBS volumes created through the CSI driver."
  type        = string
}

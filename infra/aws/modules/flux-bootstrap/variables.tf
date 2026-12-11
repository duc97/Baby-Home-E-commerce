variable "git_url" {
  description = "Git URL Flux watches (https form; the GitHub App credential lives in a Kubernetes Secret created outside Terraform)."
  type        = string
}

variable "git_branch" {
  description = "Branch Flux follows."
  type        = string
  default     = "main"
  nullable    = false
}

variable "git_path" {
  description = "Path in the repository holding the cluster definition."
  type        = string
  default     = "clusters/aws"
  nullable    = false
}

variable "git_credentials_secret_name" {
  description = "Name of the pre-created Kubernetes Secret in flux-system holding the Git credential. Only the name is referenced here; no credential is generated, so none lands in state."
  type        = string
  default     = "flux-git-credentials"
  nullable    = false
}

variable "flux_chart_version" {
  description = "fluxcd-community flux2 chart version (pinned in env.hcl)."
  type        = string
}

variable "flux_sync_chart_version" {
  description = "fluxcd-community flux2-sync chart version (pinned in env.hcl)."
  type        = string
}

variable "aws_outputs" {
  description = "Values Flux substitutes into manifests (ARNs, bucket names, region); written to the aws-outputs ConfigMap. This module is its only writer."
  type        = map(string)
  default     = {}
  nullable    = false
}

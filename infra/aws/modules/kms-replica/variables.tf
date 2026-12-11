variable "primary_key_arns" {
  description = "Multi-Region primary key ARNs by key name (output key_arns of kms-keys). Replicas are created in the region of the provider passed in."
  type        = map(string)
}

variable "alias_prefix" {
  description = "Alias prefix; must match the primary keys."
  type        = string
  default     = "nhabe"
  nullable    = false
}

variable "permission_sets" {
  description = "Permission sets keyed by name. The name InfraAdmin is matched by the break-glass patterns in bucket policies and SCPs: keep it."
  type = map(object({
    description         = string
    session_duration    = optional(string, "PT1H")
    managed_policy_arns = list(string)
  }))
}

variable "groups" {
  description = "Identity Center groups to create (people are added to them in the console)."
  type        = set(string)
}

variable "assignments" {
  description = "Which group gets which permission set on which account."
  type = list(object({
    group          = string
    permission_set = string
    account_id     = string
  }))
}

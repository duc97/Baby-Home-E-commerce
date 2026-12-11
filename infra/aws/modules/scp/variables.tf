variable "policies" {
  description = "Service control policies keyed by name. Each policy_json must stay under 5,120 characters; split large ones."
  type = map(object({
    description = string
    policy_json = string
    target_ids  = list(string) # root, OU or account IDs
  }))
}

output "state_bucket" {
  description = "Name of the state bucket."
  value       = module.bucket.bucket_id
}

output "state_key_arn" {
  description = "ARN of the multi-Region state key; paste it into live/<account>/account.hcl as state_key_arn."
  value       = module.kms.key_arns["tfstate"]
}

output "plan_role_arn" {
  description = "Plan role ARN."
  value       = module.ci_roles.plan_role_arn
}

output "apply_role_arn" {
  description = "Apply role ARN."
  value       = module.ci_roles.apply_role_arn
}

output "boundary_policy_arn" {
  description = "Workload permissions boundary ARN."
  value       = module.ci_roles.boundary_policy_arn
}

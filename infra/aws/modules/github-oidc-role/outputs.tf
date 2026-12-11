output "plan_role_arn" {
  description = "ARN of the read-only plan role."
  value       = aws_iam_role.plan.arn
}

output "apply_role_arn" {
  description = "ARN of the apply role."
  value       = aws_iam_role.apply.arn
}

output "boundary_policy_arn" {
  description = "ARN of the permissions boundary every workload role must carry."
  value       = aws_iam_policy.boundary.arn
}

output "role_arns" {
  description = "Role ARN by name."
  value       = { for k, v in aws_iam_role.this : k => v.arn }
}

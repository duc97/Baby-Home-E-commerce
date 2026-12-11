output "permission_set_arns" {
  description = "Permission set ARN by name."
  value       = { for k, v in aws_ssoadmin_permission_set.this : k => v.arn }
}

output "group_ids" {
  description = "Identity Center group ID by display name."
  value       = { for k, v in aws_identitystore_group.this : k => v.group_id }
}

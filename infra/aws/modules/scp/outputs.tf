output "policy_ids" {
  description = "Policy ID by name."
  value       = { for k, v in aws_organizations_policy.this : k => v.id }
}

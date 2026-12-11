output "key_arns" {
  description = "Key ARN by key name."
  value       = { for k, v in aws_kms_key.this : k => v.arn }
}

output "key_ids" {
  description = "Key ID by key name."
  value       = { for k, v in aws_kms_key.this : k => v.key_id }
}

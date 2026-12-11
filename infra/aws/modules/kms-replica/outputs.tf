output "key_arns" {
  description = "Replica key ARN by key name."
  value       = { for k, v in aws_kms_replica_key.this : k => v.arn }
}

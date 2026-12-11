output "instance_arn" {
  description = "DB instance ARN."
  value       = aws_db_instance.this.arn
}

output "instance_identifier" {
  description = "DB instance identifier (used by alarms)."
  value       = aws_db_instance.this.identifier
}

output "endpoint" {
  description = "Writer endpoint host:port."
  value       = aws_db_instance.this.endpoint
}

output "master_user_secret_arn" {
  description = "Secrets Manager ARN of the master credential managed by RDS (an ARN, not a value)."
  value       = aws_db_instance.this.master_user_secret[0].secret_arn
}

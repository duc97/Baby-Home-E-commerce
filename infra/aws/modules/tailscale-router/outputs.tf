output "security_group_id" {
  description = "Router security group; allow it on the cluster API (api_access_security_group_ids)."
  value       = aws_security_group.this.id
}

output "instance_id" {
  description = "Router instance ID (also reachable through SSM Session Manager as a fallback)."
  value       = aws_instance.this.id
}

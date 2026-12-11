output "vault_arn" {
  description = "Vault ARN."
  value       = aws_backup_vault.this.arn
}

output "vault_name" {
  description = "Vault name."
  value       = aws_backup_vault.this.name
}

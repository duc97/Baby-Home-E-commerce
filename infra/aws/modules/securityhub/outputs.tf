output "hub_arn" {
  description = "Security Hub ARN."
  value       = aws_securityhub_account.this.arn
}

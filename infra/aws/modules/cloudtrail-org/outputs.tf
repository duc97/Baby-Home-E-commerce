output "trail_arn" {
  description = "Trail ARN."
  value       = aws_cloudtrail.this.arn
}

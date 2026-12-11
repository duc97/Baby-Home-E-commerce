output "operator_role_arn" {
  description = "cilium-operator role ARN."
  value       = aws_iam_role.operator.arn
}

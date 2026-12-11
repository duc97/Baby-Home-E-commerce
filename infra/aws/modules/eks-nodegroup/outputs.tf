output "node_role_arn" {
  description = "Node IAM role ARN (add it to access entries only if a tool needs it)."
  value       = aws_iam_role.node.arn
}

output "node_group_names" {
  description = "Node group names by AZ."
  value       = { for k, v in aws_eks_node_group.this : k => v.node_group_name }
}

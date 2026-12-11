output "ebs_csi_role_arn" {
  description = "EBS CSI role ARN."
  value       = aws_iam_role.ebs_csi.arn
}

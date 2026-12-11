data "aws_region" "current" {}

# Per-account Security Hub; findings stay in each account (no delegated administrator for a system this size).
resource "aws_securityhub_account" "this" {
  enable_default_standards  = false
  control_finding_generator = "SECURITY_CONTROL"
  auto_enable_controls      = true
}

resource "aws_securityhub_standards_subscription" "this" {
  for_each = var.standards

  standards_arn = "arn:aws:securityhub:${data.aws_region.current.region}::standards/${each.value}"

  depends_on = [aws_securityhub_account.this]
}

resource "aws_kms_replica_key" "this" {
  for_each = var.primary_key_arns

  description             = "Replica of ${each.key}"
  primary_key_arn         = each.value
  deletion_window_in_days = 30

  tags = { protected = "true", key-name = each.key }

  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_kms_alias" "this" {
  for_each = var.primary_key_arns

  name          = "alias/${var.alias_prefix}-${each.key}"
  target_key_id = aws_kms_replica_key.this[each.key].key_id
}

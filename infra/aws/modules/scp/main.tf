locals {
  attachments = merge([
    for name, p in var.policies : {
      for t in p.target_ids : "${name}/${t}" => { policy = name, target = t }
    }
  ]...)
}

resource "aws_organizations_policy" "this" {
  for_each = var.policies

  name        = "nhabe-${each.key}"
  description = each.value.description
  type        = "SERVICE_CONTROL_POLICY"
  content     = each.value.policy_json
}

resource "aws_organizations_policy_attachment" "this" {
  for_each = local.attachments

  policy_id = aws_organizations_policy.this[each.value.policy].id
  target_id = each.value.target
}

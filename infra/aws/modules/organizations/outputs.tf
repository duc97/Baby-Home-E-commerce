output "root_id" {
  description = "Organization root ID (target of organization-wide SCPs)."
  value       = aws_organizations_organization.this.roots[0].id
}

output "organization_id" {
  description = "Organization ID (o-...)."
  value       = aws_organizations_organization.this.id
}

output "ou_ids" {
  description = "OU ID by name."
  value       = { for k, v in aws_organizations_organizational_unit.this : k => v.id }
}

output "account_ids" {
  description = "Member account ID by short name."
  value       = { for k, v in aws_organizations_account.this : k => v.id }
}

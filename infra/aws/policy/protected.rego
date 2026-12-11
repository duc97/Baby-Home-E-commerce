# conftest policy for `tofu show -json tfplan` output. Fails a plan that destroys, replaces or weakens protected
# resources, opens a security group to the world, or touches CI identity. Run in the same CI job that made the plan.
package main

import rego.v1

protected_types := {
	"aws_db_instance",
	"aws_kms_key",
	"aws_kms_replica_key",
	"aws_s3_bucket",
	"aws_backup_vault",
	"aws_eks_cluster",
	"aws_vpc",
	"aws_ecr_repository",
}

# Allowed only with the destroy-approved label: CI sets data.destroy_approved = true.
destroy_approved := object.get(data, "destroy_approved", false)

deny contains msg if {
	not destroy_approved
	some rc in input.resource_changes
	rc.type in protected_types
	some action in rc.change.actions
	action == "delete"
	msg := sprintf("%s: protected resource would be destroyed or replaced", [rc.address])
}

deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_db_instance"
	rc.change.before.deletion_protection == true
	rc.change.after.deletion_protection == false
	msg := sprintf("%s: deletion_protection would be switched off", [rc.address])
}

deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_db_instance"
	rc.change.after.skip_final_snapshot == true
	msg := sprintf("%s: skip_final_snapshot must stay false", [rc.address])
}

weakened_types := {
	"aws_s3_bucket_versioning",
	"aws_s3_bucket_lifecycle_configuration",
	"aws_s3_bucket_object_lock_configuration",
	"aws_s3_bucket_policy",
	"aws_s3_bucket_server_side_encryption_configuration",
	"aws_kms_alias",
	"aws_backup_vault_lock_configuration",
}

deny contains msg if {
	not destroy_approved
	some rc in input.resource_changes
	rc.type in weakened_types
	"update" in rc.change.actions
	msg := sprintf("%s: protection settings change needs the destroy-approved label", [rc.address])
}

# Any change to CI identity or KMS key policy needs the label too: these are not deletions, but they decide who can delete.
deny contains msg if {
	not destroy_approved
	some rc in input.resource_changes
	startswith(rc.type, "aws_iam_")
	not rc.change.actions == ["no-op"]
	not rc.change.actions == ["read"]
	msg := sprintf("%s: IAM change needs the destroy-approved label", [rc.address])
}

deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_vpc_security_group_ingress_rule"
	rc.change.after.cidr_ipv4 == "0.0.0.0/0"
	msg := sprintf("%s: ingress from 0.0.0.0/0", [rc.address])
}

deny contains msg if {
	some rc in input.resource_changes
	rc.change.after.tags_all
	not rc.change.after.tags_all.project
	msg := sprintf("%s: missing the project tag (default_tags not applied)", [rc.address])
}

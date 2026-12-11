data "aws_caller_identity" "current" {}

locals {
  account_id = data.aws_caller_identity.current.account_id
  oidc_arn   = "arn:aws:iam::${local.account_id}:oidc-provider/token.actions.githubusercontent.com"
  plan_name  = "nhabe-tf-plan"
  apply_name = "nhabe-tf-apply"
  boundary   = "nhabe-workload-boundary"
}

resource "aws_iam_openid_connect_provider" "github" {
  count = var.create_oidc_provider ? 1 : 0

  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

# ---------------------------------------------------------------- permissions boundary for every workload role
# Roles created by tf-apply must carry this boundary, so they can never exceed it (see the tf-apply policy below).
data "aws_iam_policy_document" "boundary" {
  statement {
    sid = "WorkloadCeiling"
    actions = [
      "s3:*",
      "kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey*", "kms:DescribeKey", "kms:CreateGrant",
      "ec2:Describe*", "ec2:CreateTags",
      "ec2:CreateNetworkInterface", "ec2:AttachNetworkInterface", "ec2:DeleteNetworkInterface",
      "ec2:ModifyNetworkInterfaceAttribute", "ec2:AssignPrivateIpAddresses", "ec2:UnassignPrivateIpAddresses",
      "ec2:CreateVolume", "ec2:AttachVolume", "ec2:DetachVolume", "ec2:DeleteVolume", "ec2:ModifyVolume",
      "ec2:CreateSnapshot", "ec2:DeleteSnapshot",
      "eks:DescribeCluster",
      "ecr:GetAuthorizationToken", "ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer", "ecr:BatchCheckLayerAvailability",
      "logs:*", "cloudwatch:PutMetricData",
      "ssm:GetParameter", "ssm:GetParameters", "ssm:UpdateInstanceInformation",
      "ssmmessages:*", "ec2messages:*",
      "backup:*", "backup-storage:*", "tag:GetResources",
      "rds:Describe*", "rds:ListTagsForResource", "rds:AddTagsToResource", "rds:CreateDBSnapshot", "rds:DeleteDBSnapshot",
      "rds:CopyDBSnapshot", "rds:ModifyDBSnapshot*",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_policy" "boundary" {
  name   = local.boundary
  policy = data.aws_iam_policy_document.boundary.json
}

# ---------------------------------------------------------------- tf-plan (pull requests + nightly drift on main)
data "aws_iam_policy_document" "plan_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [local.oidc_arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringLike"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repo}:pull_request", "repo:${var.github_repo}:ref:refs/heads/main"]
    }
  }

  # Self-trust so Terragrunt/OpenTofu can assume the role again from credentials that already are the role.
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "AWS"
      identifiers = ["arn:aws:iam::${local.account_id}:root"]
    }
    condition {
      test     = "ArnEquals"
      variable = "aws:PrincipalArn"
      values   = ["arn:aws:iam::${local.account_id}:role/${local.plan_name}"]
    }
  }
}

data "aws_iam_policy_document" "plan" {
  # Reads the provider needs beyond ViewOnlyAccess. No object reads: a PR must not be able to read backups or logs.
  statement {
    sid = "ProviderReads"
    actions = [
      "eks:Describe*", "eks:List*", "rds:Describe*", "rds:ListTagsForResource", "kms:Describe*", "kms:Get*", "kms:List*",
      "iam:Get*", "iam:List*", "ecr:Describe*", "ecr:List*", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy",
      "backup:Describe*", "backup:Get*", "backup:List*", "ssm:Describe*", "ssm:GetParameter",
      "s3:GetBucket*", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
      "s3:GetAccelerateConfiguration", "s3:GetObjectLockConfiguration", "s3:ListBucket",
      "organizations:Describe*", "organizations:List*", "guardduty:Get*", "guardduty:List*", "budgets:ViewBudget",
      "tag:GetResources",
    ]
    resources = ["*"]
  }

  statement {
    sid       = "StateRead"
    actions   = ["s3:GetObject", "s3:ListBucket", "s3:GetBucketVersioning"]
    resources = [var.state_bucket_arn, "${var.state_bucket_arn}/*"]
  }

  # The lock file is the only object the plan role may write or delete.
  statement {
    sid       = "StateLockFile"
    actions   = ["s3:PutObject", "s3:DeleteObject"]
    resources = ["${var.state_bucket_arn}/*.tflock"]
  }

  statement {
    sid       = "StateKey"
    actions   = ["kms:Decrypt", "kms:GenerateDataKey", "kms:DescribeKey"]
    resources = [var.state_kms_key_arn]
  }

  dynamic "statement" {
    for_each = length(var.denied_read_bucket_arns) > 0 ? [1] : []
    content {
      sid       = "NoBackupOrLogReads"
      effect    = "Deny"
      actions   = ["s3:GetObject", "s3:GetObjectVersion"]
      resources = [for a in var.denied_read_bucket_arns : "${a}/*"]
    }
  }
}

resource "aws_iam_role" "plan" {
  name                 = local.plan_name
  assume_role_policy   = data.aws_iam_policy_document.plan_trust.json
  max_session_duration = 3600
}

resource "aws_iam_role_policy_attachment" "plan_view" {
  role       = aws_iam_role.plan.name
  policy_arn = "arn:aws:iam::aws:policy/job-function/ViewOnlyAccess"
}

resource "aws_iam_role_policy" "plan" {
  name   = "plan"
  role   = aws_iam_role.plan.id
  policy = data.aws_iam_policy_document.plan.json
}

# ---------------------------------------------------------------- tf-apply (approved runs on main only)
data "aws_iam_policy_document" "apply_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [local.oidc_arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["repo:${var.github_repo}:environment:${var.apply_environment}"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:job_workflow_ref"
      values   = [var.apply_workflow_ref]
    }
  }

  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "AWS"
      identifiers = ["arn:aws:iam::${local.account_id}:root"]
    }
    condition {
      test     = "ArnEquals"
      variable = "aws:PrincipalArn"
      values   = ["arn:aws:iam::${local.account_id}:role/${local.apply_name}"]
    }
  }
}

data "aws_iam_policy_document" "apply" {
  # Roles may be created and changed only under /workload/ and only with the boundary attached.
  statement {
    sid       = "CreateBoundedRoles"
    actions   = ["iam:CreateRole", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:AttachRolePolicy"]
    resources = ["arn:aws:iam::${local.account_id}:role/workload/*"]
    condition {
      test     = "StringEquals"
      variable = "iam:PermissionsBoundary"
      values   = [aws_iam_policy.boundary.arn]
    }
  }

  statement {
    sid = "ManageWorkloadRoles"
    actions = [
      "iam:GetRole", "iam:ListRolePolicies", "iam:ListAttachedRolePolicies", "iam:GetRolePolicy", "iam:DeleteRole",
      "iam:DeleteRolePolicy", "iam:DetachRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole",
      "iam:TagRole", "iam:UntagRole", "iam:ListInstanceProfilesForRole",
    ]
    resources = ["arn:aws:iam::${local.account_id}:role/workload/*"]
  }

  statement {
    sid       = "PassWorkloadRoles"
    actions   = ["iam:PassRole"]
    resources = ["arn:aws:iam::${local.account_id}:role/workload/*"]
  }

  statement {
    sid = "WorkloadInstanceProfilesAndPolicies"
    actions = [
      "iam:CreateInstanceProfile", "iam:DeleteInstanceProfile", "iam:GetInstanceProfile", "iam:AddRoleToInstanceProfile",
      "iam:RemoveRoleFromInstanceProfile", "iam:TagInstanceProfile", "iam:CreatePolicy", "iam:DeletePolicy",
      "iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicyVersions", "iam:CreatePolicyVersion", "iam:DeletePolicyVersion",
    ]
    resources = [
      "arn:aws:iam::${local.account_id}:instance-profile/workload/*",
      "arn:aws:iam::${local.account_id}:policy/workload/*",
    ]
  }

  statement {
    sid       = "ServiceLinkedRoles"
    actions   = ["iam:CreateServiceLinkedRole", "iam:GetRole", "iam:ListRoles"]
    resources = ["*"]
  }

  # Hard stops: the CI roles, the OIDC provider and the boundary can only change through bootstrap/.
  statement {
    sid    = "ProtectCiIdentity"
    effect = "Deny"
    actions = [
      "iam:*",
    ]
    resources = [
      "arn:aws:iam::${local.account_id}:role/nhabe-tf-*",
      local.oidc_arn,
      aws_iam_policy.boundary.arn,
    ]
  }

  statement {
    sid       = "NoBoundaryRemoval"
    effect    = "Deny"
    actions   = ["iam:DeleteRolePermissionsBoundary", "iam:CreateUser", "iam:CreateAccessKey", "iam:CreateLoginProfile", "organizations:*"]
    resources = ["*"]
  }
}

resource "aws_iam_role" "apply" {
  name                 = local.apply_name
  assume_role_policy   = data.aws_iam_policy_document.apply_trust.json
  max_session_duration = 3600
}

resource "aws_iam_role_policy_attachment" "apply_power" {
  role       = aws_iam_role.apply.name
  policy_arn = "arn:aws:iam::aws:policy/PowerUserAccess"
}

resource "aws_iam_role_policy" "apply" {
  name   = "apply-iam-guard"
  role   = aws_iam_role.apply.id
  policy = data.aws_iam_policy_document.apply.json
}

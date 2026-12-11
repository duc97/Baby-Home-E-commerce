include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//config"
}

inputs = {
  delivery_bucket_name = "nhabe-log-archive-${read_terragrunt_config("${get_terragrunt_dir()}/../../../log-archive/account.hcl").locals.account_id}"
}

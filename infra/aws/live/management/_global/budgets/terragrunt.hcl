include "root" {
  path = find_in_parent_folders("root.hcl")
}

terraform {
  source = "../../../../modules//budgets"
}

inputs = {
  monthly_limit_usd = 1500
  emails            = ["REPLACE_ME@example.com"]
}

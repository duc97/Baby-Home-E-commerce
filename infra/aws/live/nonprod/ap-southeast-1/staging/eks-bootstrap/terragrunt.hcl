include "root" {
  path = find_in_parent_folders("root.hcl")
}

include "envcommon" {
  path   = "${find_in_parent_folders("_envcommon/eks-bootstrap.hcl")}"
  expose = true
}

include "root" {
  path = find_in_parent_folders("root.hcl")
}

include "envcommon" {
  path   = "${find_in_parent_folders("_envcommon/backup.hcl")}"
  expose = true
}

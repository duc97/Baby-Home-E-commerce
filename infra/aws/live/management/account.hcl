locals {
  account_id   = "111111111111" # REPLACE with the real 12-digit account ID
  account_name = "management"
  # Output state_key_arn of bootstrap/management; fill in after the first bootstrap apply.
  state_key_arn = "arn:aws:kms:ap-southeast-1:111111111111:key/mrk-REPLACE_AFTER_BOOTSTRAP"
}

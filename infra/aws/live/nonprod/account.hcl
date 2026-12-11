locals {
  account_id   = "444444444444" # REPLACE with the real 12-digit account ID
  account_name = "nonprod"
  # Output state_key_arn of bootstrap/nonprod; fill in after the first bootstrap apply.
  state_key_arn = "arn:aws:kms:ap-southeast-1:444444444444:key/mrk-REPLACE_AFTER_BOOTSTRAP"
}

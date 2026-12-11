locals {
  account_id   = "222222222222" # REPLACE with the real 12-digit account ID
  account_name = "log-archive"
  # Output state_key_arn of bootstrap/log-archive; fill in after the first bootstrap apply.
  state_key_arn = "arn:aws:kms:ap-southeast-1:222222222222:key/mrk-REPLACE_AFTER_BOOTSTRAP"
}

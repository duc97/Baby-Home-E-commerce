locals {
  account_id   = "333333333333" # REPLACE with the real 12-digit account ID
  account_name = "prod"
  # Output state_key_arn of bootstrap/prod; fill in after the first bootstrap apply.
  state_key_arn = "arn:aws:kms:ap-southeast-1:333333333333:key/mrk-REPLACE_AFTER_BOOTSTRAP"
}

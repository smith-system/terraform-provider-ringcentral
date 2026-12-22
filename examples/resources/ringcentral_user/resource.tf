# Creates a user. This needs a free licence on the account.
resource "ringcentral_user" "casey" {
  first_name       = "Casey"
  last_name        = "Reed"
  email            = "casey.reed@example.com"
  extension_number = "150"
  job_title        = "Dispatcher"
  department       = "Operations"
}

# A user that destroy really deletes. Its direct numbers stay on the account as company numbers.
resource "ringcentral_user" "seasonal" {
  first_name = "Morgan"
  last_name  = "Vale"
  email      = "morgan.vale@example.com"

  allow_delete       = true
  keep_phone_numbers = true
}

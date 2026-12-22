# Gives a number from the account's inventory to a user as a direct number.
resource "ringcentral_phone_number_assignment" "casey_direct" {
  phone_number_id = "7101"
  extension_id    = ringcentral_user.casey.id
}

# Moves a number that another extension has now. Without allow_reassign this fails.
resource "ringcentral_phone_number_assignment" "front_desk" {
  phone_number_id = "7002"
  extension_id    = "1002"
  allow_reassign  = true
}

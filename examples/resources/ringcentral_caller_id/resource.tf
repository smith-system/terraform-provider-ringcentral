# Shows the user's direct number on RingOut and desk phone calls and hides the caller ID in the mobile app.
resource "ringcentral_caller_id" "casey" {
  extension_id = ringcentral_user.casey.id

  by_feature = {
    RingOut   = { type = "PhoneNumber", phone_number_id = "7002" }
    MobileApp = { type = "Blocked" }
  }

  by_device = {
    "8001" = { type = "PhoneNumber", phone_number_id = "7002" }
  }

  extension_name_for_outbound_calls = true
}

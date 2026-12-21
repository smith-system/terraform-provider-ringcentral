# On Saturday mornings, calls to this user from one customer go to the support queue.
resource "ringcentral_answering_rule" "weekend_cover" {
  extension_id          = "1001"
  name                  = "Weekend cover"
  call_handling_action  = "TransferToExtension"
  transfer_extension_id = ringcentral_call_queue.support.id

  callers = [{ caller_id = "+15555550142", name = "Example Customer" }]

  schedule = {
    weekly_ranges = {
      saturday = [{ from = "08:00", to = "12:00" }]
    }
  }
}

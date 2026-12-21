resource "ringcentral_ivr_menu" "main" {
  name             = "Main Menu"
  extension_number = "300"

  prompt = {
    mode = "TextToSpeech"
    text = "Thank you for calling Example Company. For sales, press 1. For support, press 2. To hear this again, press star."
  }

  actions = [
    { input = "1", action = "Connect", extension_id = ringcentral_call_queue.sales.id },
    { input = "2", action = "Connect", extension_id = ringcentral_call_queue.support.id },
    { input = "9", action = "Transfer", phone_number = "+15555550123" },
    { input = "Star", action = "Repeat" },
  ]
}

resource "ringcentral_ivr_prompt" "main_greeting" {
  source   = "${path.module}/audio/main-greeting.mp3"
  filename = "Main greeting"
}

resource "ringcentral_ivr_menu" "front_desk" {
  name = "Front Desk Menu"

  prompt = {
    mode     = "Audio"
    audio_id = ringcentral_ivr_prompt.main_greeting.id
  }

  actions = [
    { input = "1", action = "Connect", extension_id = "1001" },
    { input = "Star", action = "Repeat" },
  ]
}

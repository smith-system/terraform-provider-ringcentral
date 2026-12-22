resource "ringcentral_greeting" "voicemail" {
  extension_id      = "1001"
  type              = "Voicemail"
  answering_rule_id = "business-hours-rule"
  source            = "${path.module}/audio/voicemail.wav"
}

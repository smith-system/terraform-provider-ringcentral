resource "ringcentral_ivr_menu" "riverside" {
  name = "Riverside Menu"
  prompt = {
    mode = "TextToSpeech"
    text = "Thank you for calling the Riverside office."
  }
}

resource "ringcentral_site" "riverside" {
  name             = "Riverside Office"
  extension_number = "45"
  caller_id_name   = "RIVERSIDE"
  email            = "riverside@example.com"
  code             = "RIV"
  timezone_id      = "58"
  time_format      = "12h"

  business_address = {
    street  = "200 Example Avenue"
    city    = "Riverside"
    state   = "CA"
    zip     = "92501"
    country = "United States"
  }

  ivr = {
    top_menu_id = ringcentral_ivr_menu.riverside.id
  }
}

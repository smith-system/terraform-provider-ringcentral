# Send calls to the main number straight to the holiday menu over the winter break.
resource "ringcentral_company_answering_rule" "winter_break" {
  name                 = "Winter break"
  call_handling_action = "Bypass"
  bypass_extension_id  = ringcentral_ivr_menu.holiday.id
  called_numbers       = ["+15555550100"]

  schedule = {
    ranges = [{ from = "2030-12-24T00:00:00", to = "2031-01-02T00:00:00" }]
  }
}

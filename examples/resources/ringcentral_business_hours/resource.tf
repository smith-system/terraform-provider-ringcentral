# Company hours: Monday to Thursday 8 to 5, Friday 8 to 3, closed at the weekend.
resource "ringcentral_business_hours" "company" {
  weekly_ranges = {
    monday    = [{ from = "08:00", to = "17:00" }]
    tuesday   = [{ from = "08:00", to = "17:00" }]
    wednesday = [{ from = "08:00", to = "17:00" }]
    thursday  = [{ from = "08:00", to = "17:00" }]
    friday    = [{ from = "08:00", to = "15:00" }]
  }
}

# Hours of one call queue, with a lunch break.
resource "ringcentral_business_hours" "support" {
  extension_id = ringcentral_call_queue.support.id

  weekly_ranges = {
    monday = [
      { from = "08:00", to = "12:00" },
      { from = "13:00", to = "17:00" },
    ]
  }
}

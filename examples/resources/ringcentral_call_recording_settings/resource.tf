resource "ringcentral_call_recording_settings" "this" {
  on_demand = {
    enabled = true
  }

  automatic = {
    enabled                    = true
    outbound_call_announcement = true
    allow_mute                 = false
  }
}

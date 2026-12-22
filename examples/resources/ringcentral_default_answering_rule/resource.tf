# During business hours the support queue rings its members in a fixed order, and after three minutes hands over to backup.
resource "ringcentral_default_answering_rule" "support_hours" {
  extension_id         = ringcentral_call_queue.support.id
  rule                 = "business-hours-rule"
  call_handling_action = "AgentQueue"

  queue = {
    transfer_mode               = "FixedOrder"
    fixed_order_agent_ids       = ["1001", "1002"]
    agent_timeout               = 20
    wrap_up_time                = 15
    hold_time                   = 180
    hold_time_expiration_action = "TransferToExtension"
    max_callers                 = 10
    max_callers_action          = "Voicemail"
    transfer                    = [{ extension_id = ringcentral_call_queue.backup.id, action = "HoldTimeExpiration" }]
  }

  voicemail = {
    enabled                = true
    recipient_extension_id = ringcentral_call_queue.support.id
  }
}

# During business hours this user's apps ring three times, then the mobile phone rings.
resource "ringcentral_default_answering_rule" "avery_hours" {
  extension_id         = "1001"
  rule                 = "business-hours-rule"
  call_handling_action = "ForwardCalls"

  forwarding = {
    notify_my_soft_phones   = true
    soft_phones_always_ring = false
    soft_phones_ring_count  = 3
    ringing_mode            = "Sequentially"
    rules = [
      { index = 1, ring_count = 4, forwarding_number_ids = [ringcentral_forwarding_number.avery_mobile.id] },
    ]
  }
}

# After hours the same user's calls go straight to voicemail.
resource "ringcentral_default_answering_rule" "avery_after_hours" {
  extension_id         = "1001"
  rule                 = "after-hours-rule"
  call_handling_action = "TakeMessagesOnly"
}

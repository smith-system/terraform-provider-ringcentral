# Changelog

## 0.2.2

- Settings inside the `queue`, `forwarding` and `voicemail` blocks of the answering rule resources that RingCentral
  does not report, such as `hold_audio_interruption_period` while the mode is `Never` or `no_answer_action` on a
  rule that has none, now plan as null instead of "known after apply" when the rule is updated.
- The same holds for the `index`, `ring_count` and `enabled` of a forwarding ring group, for
  `prompt.language_id` of `ringcentral_ivr_menu`, and for the blocks of `ringcentral_call_recording_settings`.
  Adding a call recording block to an existing resource no longer fails with an inconsistent result.
- After a write, state keeps every value the plan had settled on. A value RingCentral starts to report because
  of the write shows up on the next refresh.

## 0.2.1

- The account's phone number list is read once per provider run and shared by every
  `ringcentral_phone_number_assignment` resource and the `ringcentral_phone_numbers` data source. A plan with
  hundreds of assignments now makes one paged list call instead of one per resource.
- Before `ringcentral_phone_number_assignment` moves a number, it reads that one number again to check who
  holds it, so the `allow_reassign` guard does not decide on the shared list alone.

## 0.2.0

New resources:

- Call routing: `ringcentral_default_answering_rule`, `ringcentral_company_default_answering_rule`,
  `ringcentral_call_queue_overflow`, `ringcentral_forwarding_number`, `ringcentral_ivr_prompt`,
  `ringcentral_greeting`.
- People and access: `ringcentral_user`, `ringcentral_extension_roles`, `ringcentral_caller_id`,
  `ringcentral_phone_number_assignment`.
- Account structure: `ringcentral_site`, `ringcentral_call_monitoring_group`,
  `ringcentral_paging_group_members`, `ringcentral_emergency_location`, `ringcentral_custom_field`,
  `ringcentral_message_template`, `ringcentral_call_recording_settings`.

Changed:

- `ringcentral_answering_rule` gains the optional `queue`, `forwarding`, `voicemail` and `greetings` blocks and
  the actions `AgentQueue` and `SharedLines`.
- `ringcentral_company_answering_rule` gains `greetings`.

## 0.1.1

First published release. Version 0.1.0 was withdrawn before it reached a registry; 0.1.1 has the same content.

Data sources: `ringcentral_account`, `ringcentral_service_info`, `ringcentral_extensions`,
`ringcentral_phone_numbers`, `ringcentral_sites`, `ringcentral_call_queues`, `ringcentral_ivr_menus`,
`ringcentral_user_roles`.

Resources: `ringcentral_call_queue`, `ringcentral_ivr_menu`, `ringcentral_business_hours`,
`ringcentral_company_answering_rule`, `ringcentral_answering_rule`, `ringcentral_user_role`,
`ringcentral_extension`.

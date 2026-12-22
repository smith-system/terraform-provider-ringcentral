# After hours, calls to company numbers skip the company greeting and go to the after hours menu.
resource "ringcentral_company_default_answering_rule" "after_hours" {
  rule                 = "after-hours-rule"
  call_handling_action = "Bypass"
  bypass_extension_id  = ringcentral_ivr_menu.after_hours.id
}

# During business hours callers hear a custom company greeting and can reach the operator.
resource "ringcentral_company_default_answering_rule" "business_hours" {
  rule                 = "business-hours-rule"
  call_handling_action = "Operator"
  greetings            = [{ type = "Company", custom_id = "9100" }]
}

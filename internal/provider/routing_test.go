package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/smith-system/terraform-provider-ringcentral/internal/rcmock"
)

func routingLastBody(s *rcmock.Server, method, suffix string) string {
	calls := s.Find(method, suffix)
	if len(calls) == 0 {
		return ""
	}
	return calls[len(calls)-1].Body
}

func routingNoDeletes(s *rcmock.Server, suffix string) error {
	return expect("delete calls on "+suffix, len(s.Find("DELETE", suffix)), 0)
}

func routingContains(what, got string, wants ...string) error {
	for _, want := range wants {
		if !strings.Contains(got, want) {
			return fmt.Errorf("%s = %s, lacks %s", what, got, want)
		}
	}
	return nil
}

func TestForwardingNumberResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_forwarding_number.cell"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_forwarding_number" "cell" {
  extension_id = "1002"
  %s
}`, settings)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("forwarding numbers after destroy", s.Len(rcmock.ForwardingNumbers("1002")), 0); err != nil {
				return err
			}
			return expect("delete calls", len(s.Find("DELETE", "/extension/1002/forwarding-number/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`
  phone_number = "+15555550160"
  type         = "Mobile"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "label", "Mobile"),
					resource.TestCheckResourceAttr(name, "type", "Mobile"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						return expect("create body", routingLastBody(s, "POST", "/extension/1002/forwarding-number"),
							`{"phoneNumber":"+15555550160","type":"Mobile"}`)
					},
				),
			},
			{
				Config: config(`
  phone_number = "+15555550161"
  label        = "Warehouse"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "label", "Warehouse"),
					resource.TestCheckResourceAttr(name, "type", "Other"),
					check(func() error {
						return expect("update body", routingLastBody(s, "PUT", "/forwarding-number/"+id),
							`{"phoneNumber":"+15555550161","label":"Warehouse","type":"Other"}`)
					}),
				),
			},
			{
				ResourceName: name, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return "1002/" + id, nil },
			},
			{
				Config: config(`
  phone_number = "+15555550161"
  type         = "Home"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "label", "Home"),
					check(func() error {
						return expect("update body", routingLastBody(s, "PUT", "/forwarding-number/"+id),
							`{"phoneNumber":"+15555550161","type":"Home"}`)
					}),
				),
			},
			{
				PreConfig: func() { s.DropForwardingNumber("1002", id) },
				Config: config(`
  phone_number = "+15555550161"
  type         = "Home"`),
				Check: func(st *terraform.State) error {
					gone := id
					var err error
					if id, err = stateID(st, name); err != nil {
						return err
					}
					if id == gone {
						return fmt.Errorf("the forwarding number %s was not created again", gone)
					}
					return expect("create calls", len(s.Find("POST", "/extension/1002/forwarding-number")), 2)
				},
			},
		},
	})
}

func TestForwardingNumberLabelNeedsTypeOther(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_forwarding_number" "bad" {
  extension_id = "1002"
  phone_number = "+15555550160"
  type         = "Mobile"
  label        = "Warehouse"
}`,
			ExpectError: regexp.MustCompile(`label needs type Other`),
		}},
	})
}

func TestCallQueueOverflowResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_call_queue_overflow.support"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_call_queue" "backup" {
  name  = "Backup Queue"
  email = "backup@example.com"
}
resource "ringcentral_call_queue" "night" {
  name  = "Night Queue"
  email = "night@example.com"
}
resource "ringcentral_call_queue_overflow" "support" {
  call_queue_id = "2001"
  %s
}`, settings)
	}
	var backup, night string
	const path = "/extension/2001/overflow-settings"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("destroy body", routingLastBody(s, "PUT", path), `{"enabled":false,"items":[]}`); err != nil {
				return err
			}
			if err := routingNoDeletes(s, path); err != nil {
				return err
			}
			return expect("overflow after destroy", s.Object(rcmock.OverflowCollection, "2001"), `{"enabled":false}`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`overflow_queue_ids = [ringcentral_call_queue.backup.id, ringcentral_call_queue.night.id]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "2001"),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttrPair(name, "overflow_queue_ids.0", "ringcentral_call_queue.backup", "id"),
					resource.TestCheckResourceAttrPair(name, "overflow_queue_ids.1", "ringcentral_call_queue.night", "id"),
					func(st *terraform.State) (err error) {
						if backup, err = stateID(st, "ringcentral_call_queue.backup"); err != nil {
							return err
						}
						if night, err = stateID(st, "ringcentral_call_queue.night"); err != nil {
							return err
						}
						return expect("create body", routingLastBody(s, "PUT", path),
							fmt.Sprintf(`{"enabled":true,"items":[{"id":%q},{"id":%q}]}`, backup, night))
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config(`
  enabled            = false
  overflow_queue_ids = [ringcentral_call_queue.night.id]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "enabled", "false"),
					resource.TestCheckResourceAttr(name, "overflow_queue_ids.#", "1"),
					check(func() error {
						return expect("update body", routingLastBody(s, "PUT", path), fmt.Sprintf(`{"enabled":false,"items":[{"id":%q}]}`, night))
					}),
				),
			},
		},
	})
}

func TestDefaultAnsweringRuleResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_default_answering_rule.support_hours"
	const path = "/extension/2001/answering-rule/business-hours-rule"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_default_answering_rule" "support_hours" {
  extension_id = "2001"
  rule         = "business-hours-rule"
  %s
}`, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := routingNoDeletes(s, path); err != nil {
				return err
			}
			if err := expect("rule writes", len(s.Find("PUT", path)), 2); err != nil {
				return err
			}
			return routingContains("rule after destroy", s.Object(rcmock.RulesCollection("2001"), "business-hours-rule"),
				`"transferMode":"Rotating"`, `"holdTime":120`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`
  queue = {
    transfer_mode               = "FixedOrder"
    hold_time                   = 120
    max_callers                 = 5
    max_callers_action          = "TransferToExtension"
    hold_time_expiration_action = "UnconditionalForwarding"
    no_answer_action            = "WaitPrimaryMembers"
    transfer                    = [{ extension_id = "1002", action = "MaxCallers" }]
    unconditional_forwarding    = [{ phone_number = "+15555550170", action = "HoldTimeExpiration" }]
    fixed_order_agent_ids       = ["1002", "1001"]
  }
  voicemail = { enabled = true }
  greetings = [{ type = "HoldMusic", preset_id = "66321" }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "2001/business-hours-rule"),
					resource.TestCheckResourceAttr(name, "call_handling_action", "AgentQueue"),
					resource.TestCheckResourceAttr(name, "queue.agent_timeout", "20"),
					resource.TestCheckResourceAttr(name, "queue.wrap_up_time", "15"),
					resource.TestCheckResourceAttr(name, "queue.hold_audio_interruption_mode", "Never"),
					resource.TestCheckNoResourceAttr(name, "queue.hold_audio_interruption_period"),
					resource.TestCheckResourceAttr(name, "queue.fixed_order_agent_ids.0", "1002"),
					resource.TestCheckResourceAttr(name, "voicemail.recipient_extension_id", "2001"),
					resource.TestCheckResourceAttr(name, "greetings.#", "1"),
					resource.TestCheckNoResourceAttr(name, "forwarding.%"),
					resource.TestCheckNoResourceAttr(name, "screening"),
					check(func() error {
						return expect("adopt body", routingLastBody(s, "PUT", path), `{"queue":{"transferMode":"FixedOrder",`+
							`"transfer":[{"extension":{"id":"1002"},"action":"MaxCallers"}],"noAnswerAction":"WaitPrimaryMembers",`+
							`"fixedOrderAgents":[{"extension":{"id":"1002"},"index":1},{"extension":{"id":"1001"},"index":2}],`+
							`"holdTimeExpirationAction":"UnconditionalForwarding","holdTime":120,"maxCallers":5,`+
							`"maxCallersAction":"TransferToExtension",`+
							`"unconditionalForwarding":[{"phoneNumber":"+15555550170","action":"HoldTimeExpiration"}]},`+
							`"voicemail":{"enabled":true},"greetings":[{"type":"HoldMusic","preset":{"id":"66321"}}]}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"greetings"}},
			{
				Config: config(`
  call_handling_action = "AgentQueue"
  queue = {
    transfer_mode               = "Rotating"
    max_callers_action          = "Voicemail"
    hold_time_expiration_action = "Voicemail"
    transfer                    = []
    unconditional_forwarding    = []
    fixed_order_agent_ids       = []
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "queue.transfer_mode", "Rotating"),
					resource.TestCheckResourceAttr(name, "queue.hold_time", "120"),
					resource.TestCheckResourceAttr(name, "queue.transfer.#", "0"),
					resource.TestCheckResourceAttr(name, "queue.fixed_order_agent_ids.#", "0"),
					resource.TestCheckNoResourceAttr(name, "voicemail.%"),
					resource.TestCheckNoResourceAttr(name, "greetings.#"),
					check(func() error {
						return expect("update body", routingLastBody(s, "PUT", path), `{"callHandlingAction":"AgentQueue",`+
							`"queue":{"transferMode":"Rotating","transfer":[],"noAnswerAction":"WaitPrimaryMembers",`+
							`"fixedOrderAgents":[],"holdAudioInterruptionMode":"Never","holdTimeExpirationAction":"Voicemail",`+
							`"agentTimeout":20,"wrapUpTime":15,"holdTime":120,"maxCallers":5,"maxCallersAction":"Voicemail",`+
							`"unconditionalForwarding":[]}}`)
					}),
				),
			},
		},
	})
}

func TestDefaultAnsweringRuleForwarding(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_default_answering_rule.avery_hours"
	const path = "/extension/1001/answering-rule/business-hours-rule"
	config := func(second string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_forwarding_number" "home" {
  extension_id = "1001"
  phone_number = "+15555550162"
  type         = "Home"
}
resource "ringcentral_default_answering_rule" "avery_hours" {
  extension_id         = "1001"
  rule                 = "business-hours-rule"
  call_handling_action = "ForwardCalls"
  screening            = "UnknownCallerId"
  forwarding = {
    soft_phones_always_ring  = false
    soft_phones_ring_count   = 3
    soft_phones_position_top = true
    rules = [
      { index = 1, ring_count = 4, forwarding_number_ids = ["8001"] },
      { %s, forwarding_number_ids = [ringcentral_forwarding_number.home.id] },
    ]
  }
}`, second)
	}
	var home string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := routingNoDeletes(s, path); err != nil {
				return err
			}
			return expect("forwarding numbers after destroy", s.Len(rcmock.ForwardingNumbers("1001")), 2)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`ring_count = 6, enabled = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "screening", "UnknownCallerId"),
					resource.TestCheckResourceAttr(name, "forwarding.notify_my_soft_phones", "true"),
					resource.TestCheckResourceAttr(name, "forwarding.soft_phones_position_top", "true"),
					resource.TestCheckResourceAttr(name, "forwarding.ringing_mode", "Sequentially"),
					resource.TestCheckResourceAttr(name, "forwarding.rules.#", "2"),
					resource.TestCheckResourceAttr(name, "forwarding.rules.0.enabled", "true"),
					resource.TestCheckResourceAttr(name, "forwarding.rules.1.enabled", "false"),
					resource.TestCheckNoResourceAttr(name, "forwarding.rules.1.index"),
					resource.TestCheckNoResourceAttr(name, "queue.%"),
					func(st *terraform.State) (err error) {
						if home, err = stateID(st, "ringcentral_forwarding_number.home"); err != nil {
							return err
						}
						for _, r := range s.Find("GET", path) {
							if r.Query != "showInactiveNumbers=true" {
								return fmt.Errorf("rule read without inactive numbers: %q", r.Query)
							}
						}
						return expect("adopt body", routingLastBody(s, "PUT", path), `{"callHandlingAction":"ForwardCalls",`+
							`"screening":"UnknownCallerId","forwarding":{"softPhonesRingCount":3,"softPhonesAlwaysRing":false,"softPhonesPositionTop":true,`+
							`"rules":[{"index":1,"ringCount":4,"forwardingNumbers":[{"id":"8001"}]},`+
							`{"ringCount":6,"enabled":false,"forwardingNumbers":[{"id":"`+home+`"}]}]},"showInactiveNumbers":true}`)
					},
				),
			},
			{
				Config: config(`index = 2, ring_count = 6, enabled = true`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "forwarding.rules.#", "2"),
					resource.TestCheckResourceAttr(name, "forwarding.rules.1.enabled", "true"),
					resource.TestCheckResourceAttr(name, "forwarding.rules.1.index", "2"),
					check(func() error {
						return routingContains("update body", routingLastBody(s, "PUT", path),
							`{"index":2,"ringCount":6,"enabled":true,"forwardingNumbers":[{"id":"`+home+`"}]}`,
							`"notifyMySoftPhones":true`, `"softPhonesPositionTop":true`, `"ringingMode":"Sequentially"`)
					}),
				),
			},
			{
				ResourceName: name, ImportState: true, ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"greetings", "voicemail"},
			},
		},
	})
}

func TestDefaultAnsweringRuleRejectsBadInput(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	rule := func(ruleName, settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_default_answering_rule" "bad" {
  extension_id = "1001"
  rule         = %q
  %s
}`, ruleName, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: rule("lunch-rule", ""), ExpectError: regexp.MustCompile(`rule value must be one of`)},
			{
				Config:      rule("after-hours-rule", `greetings = [{ type = "Voicemail", preset_id = "66310", custom_id = "9100" }]`),
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      rule("after-hours-rule", `greetings = [{ type = "Voicemail" }]`),
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      rule("after-hours-rule", `forwarding = { rules = [{ forwarding_number_ids = [] }] }`),
				ExpectError: regexp.MustCompile(`forwarding_number_ids set must contain at least`),
			},
			{
				Config:      rule("after-hours-rule", `queue = { wrap_up_time = 301 }`),
				ExpectError: regexp.MustCompile(`wrap_up_time value must be between 0 and 300`),
			},
			{
				Config:       rule("after-hours-rule", ""),
				ResourceName: "ringcentral_default_answering_rule.bad", ImportState: true, ImportStateId: "1001/lunch-rule",
				ExpectError: regexp.MustCompile(`Invalid import id`),
			},
		},
	})
	if err := expect("writes", len(s.Writes()), 0); err != nil {
		t.Error(err)
	}
}

func TestCallQueueOverflowForbiddenIsExplained(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("PUT", "/restapi/v1.0/account/~/extension/2001/overflow-settings")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_call_queue_overflow" "denied" {
  call_queue_id      = "2001"
  overflow_queue_ids = []
}`,
			ExpectError: regexp.MustCompile(`(?s)Unable to update the RingCentral call queue overflow settings.*"CallQueueToCallQueue"`),
		}},
	})
}

func TestCompanyDefaultAnsweringRuleResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_company_default_answering_rule.after_hours"
	const path = "/account/~/answering-rule/after-hours-rule"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_company_default_answering_rule" "after_hours" {
  rule = "after-hours-rule"
  %s
}`, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := routingNoDeletes(s, path); err != nil {
				return err
			}
			return routingContains("rule after destroy", s.Object(rcmock.RulesCollection("company"), "after-hours-rule"),
				`"callHandlingAction":"Operator"`, `"id":"66402"`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`
  call_handling_action = "Bypass"
  bypass_extension_id  = "3001"
  greetings            = [{ type = "Company", custom_id = "9100" }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "after-hours-rule"),
					resource.TestCheckResourceAttr(name, "greetings.0.custom_id", "9100"),
					check(func() error {
						return expect("adopt body", routingLastBody(s, "PUT", path), `{"callHandlingAction":"Bypass",`+
							`"extension":{"id":"3001"},"greetings":[{"type":"Company","custom":{"id":"9100"}}]}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config(`
  call_handling_action = "Operator"
  greetings            = [{ type = "Company", preset_id = "66402" }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "bypass_extension_id"),
					resource.TestCheckResourceAttr(name, "greetings.0.preset_id", "66402"),
					check(func() error {
						return expect("update body", routingLastBody(s, "PUT", path),
							`{"callHandlingAction":"Operator","greetings":[{"type":"Company","preset":{"id":"66402"}}]}`)
					}),
				),
			},
			{
				Config: config(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "call_handling_action", "Operator"),
					resource.TestCheckNoResourceAttr(name, "greetings.#"),
				),
			},
		},
	})
}

func TestAnsweringRuleRoutingBlocks(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const lunch, vip = "ringcentral_answering_rule.lunch", "ringcentral_answering_rule.vip"
	config := func(holdTime, greetings, ringCount string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_answering_rule" "lunch" {
  extension_id         = "2001"
  name                 = "Lunch"
  call_handling_action = "AgentQueue"
  schedule = {
    weekly_ranges = {
      monday = [{ from = "12:00", to = "13:00" }]
    }
  }
  queue = {
    transfer_mode                  = "Simultaneous"
    agent_timeout                  = 15
    hold_time                      = %s
    max_callers                    = 3
    max_callers_action             = "Announcement"
    hold_audio_interruption_mode   = "Periodically"
    hold_audio_interruption_period = 30
  }
  voicemail = { enabled = true, recipient_extension_id = "1002" }
  greetings = %s
}
resource "ringcentral_answering_rule" "vip" {
  extension_id         = "1001"
  name                 = "VIP callers"
  call_handling_action = "ForwardCalls"
  callers              = [{ caller_id = "+15555550177" }]
  forwarding = {
    ringing_mode = "Simultaneously"
    rules        = [{ index = 1, ring_count = %s, enabled = true, forwarding_number_ids = ["8001"] }]
  }
}`, holdTime, greetings, ringCount)
	}
	importID := func(extension, resourceName string) resource.ImportStateIdFunc {
		return func(st *terraform.State) (string, error) {
			id, err := stateID(st, resourceName)
			return extension + "/" + id, err
		}
	}
	var vipID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: config("60", `[{ type = "Introductory", preset_id = "66302" }, { type = "Voicemail", custom_id = "9200" }]`, "5"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(lunch, "queue.hold_time", "60"),
					resource.TestCheckNoResourceAttr(lunch, "queue.wrap_up_time"),
					resource.TestCheckNoResourceAttr(lunch, "queue.transfer.#"),
					resource.TestCheckResourceAttr(lunch, "greetings.#", "2"),
					resource.TestCheckResourceAttr(vip, "forwarding.rules.0.ring_count", "5"),
					resource.TestCheckNoResourceAttr(vip, "forwarding.notify_my_soft_phones"),
					resource.TestCheckNoResourceAttr(vip, "forwarding.soft_phones_position_top"),
					func(st *terraform.State) (err error) {
						if vipID, err = stateID(st, vip); err != nil {
							return err
						}
						reads := s.Find("GET", "/extension/1001/answering-rule/"+vipID)
						if len(reads) == 0 || reads[0].Query != "showInactiveNumbers=true" {
							return fmt.Errorf("the new forwarding rule was not read back with inactive numbers: %v", reads)
						}
						if err := routingContains("vip create body", routingLastBody(s, "POST", "/extension/1001/answering-rule"),
							`"type":"Custom"`, `"forwarding":{"ringingMode":"Simultaneously","rules":[{"index":1,"ringCount":5,`+
								`"enabled":true,"forwardingNumbers":[{"id":"8001"}]}]}}`); err != nil {
							return err
						}
						return routingContains("lunch create body", routingLastBody(s, "POST", "/extension/2001/answering-rule"),
							`"callHandlingAction":"AgentQueue","queue":{"transferMode":"Simultaneous","holdAudioInterruptionMode":`+
								`"Periodically","holdAudioInterruptionPeriod":30,"agentTimeout":15,"holdTime":60,"maxCallers":3,`+
								`"maxCallersAction":"Announcement"},"voicemail":{"enabled":true,"recipient":{"id":"1002"}},`+
								`"greetings":[`, `{"type":"Introductory","preset":{"id":"66302"}}`,
							`{"type":"Voicemail","custom":{"id":"9200"}}`)
					},
				),
			},
			{ResourceName: lunch, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID("2001", lunch)},
			{ResourceName: vip, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID("1001", vip)},
			{
				Config: config("90", `[{ type = "Introductory", preset_id = "66303" }]`, "7"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(lunch, "queue.hold_time", "90"),
					resource.TestCheckResourceAttr(lunch, "greetings.#", "1"),
					resource.TestCheckResourceAttr(vip, "forwarding.rules.0.ring_count", "7"),
					check(func() error {
						if err := routingContains("vip update body", routingLastBody(s, "PUT", "/extension/1001/answering-rule/"+vipID),
							`"ringCount":7`, `"showInactiveNumbers":true`); err != nil {
							return err
						}
						calls := s.Find("PUT", "")
						for _, c := range calls {
							if strings.Contains(c.Path, "/extension/2001/answering-rule/") {
								return routingContains("lunch update body", c.Body, `"holdTime":90`,
									`"greetings":[{"type":"Introductory","preset":{"id":"66303"}}]`)
							}
						}
						return fmt.Errorf("no update of the lunch rule in %d calls", len(calls))
					}),
				),
			},
		},
	})
}

func TestCompanyAnsweringRuleGreetings(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_company_answering_rule.holiday"
	config := func(greeting string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_company_answering_rule" "holiday" {
  name                 = "Holiday"
  call_handling_action = "Disconnect"
  greetings            = [{ type = "Company", %s }]
}`, greeting)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: config(`preset_id = "66402"`),
				Check: check(func() error {
					return routingContains("create body", routingLastBody(s, "POST", "/account/~/answering-rule"),
						`"greetings":[{"type":"Company","preset":{"id":"66402"}}]`)
				}),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config(`custom_id = "9300"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "greetings.0.custom_id", "9300"),
					resource.TestCheckNoResourceAttr(name, "greetings.0.preset_id"),
					check(func() error {
						return routingContains("update body", routingLastBody(s, "PUT", ""), `"greetings":[{"type":"Company","custom":{"id":"9300"}}]`)
					}),
				),
			},
		},
	})
}

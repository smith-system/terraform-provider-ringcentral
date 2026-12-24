package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func plannedNull(name, attribute string) plancheck.PlanCheck {
	return plancheck.ExpectKnownValue(name, tfjsonpath.New("queue").AtMapKey(attribute), knownvalue.Null())
}

func TestDefaultAnsweringRuleOmittedQueueFieldsPlanAsNull(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_default_answering_rule.support"
	const path = "/extension/2001/answering-rule/business-hours-rule"
	config := func(queue string) string {
		return providerBlock(s) + fmt.Sprintf(`
import {
  to = ringcentral_default_answering_rule.support
  id = "2001/business-hours-rule"
}
resource "ringcentral_default_answering_rule" "support" {
  extension_id = "2001"
  rule         = "business-hours-rule"
  queue = {
    %s
  }
  voicemail = { enabled = true }
  greetings = [
    { type = "Introductory", preset_id = "66301" },
    { type = "HoldMusic", preset_id = "66320" },
    { type = "Voicemail", preset_id = "66310" },
  ]
}`, queue)
	}
	unchanged := "transfer_mode = \"Rotating\"\n    hold_time     = 180"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: config(unchanged),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "queue.hold_audio_interruption_period"),
					resource.TestCheckNoResourceAttr(name, "queue.no_answer_action"),
					resource.TestCheckResourceAttr(name, "queue.hold_audio_interruption_mode", "Never"),
					check(func() error { return expect("writes after import", len(s.Writes()), 0) }),
				),
			},
			{
				Config:   config(unchanged),
				PlanOnly: true,
			},
			{
				Config: config("transfer_mode = \"Rotating\"\n    hold_time     = 240"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
					plannedNull(name, "hold_audio_interruption_period"),
					plannedNull(name, "no_answer_action"),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("queue").AtMapKey("agent_timeout"), knownvalue.Int64Exact(20)),
					plancheck.ExpectKnownValue(name, tfjsonpath.New("voicemail").AtMapKey("recipient_extension_id"), knownvalue.StringExact("2001")),
				}},
				Check: check(func() error {
					body := routingLastBody(s, "PUT", path)
					for _, unwanted := range []string{"holdAudioInterruptionPeriod", "noAnswerAction"} {
						if strings.Contains(body, unwanted) {
							return fmt.Errorf("update body %s must not send %s", body, unwanted)
						}
					}
					return routingContains("update body", body, `"holdTime":240`)
				}),
			},
			{
				Config: config("transfer_mode                = \"Rotating\"\n    hold_time                    = 240\n" +
					"    hold_audio_interruption_mode = \"Periodically\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plannedNull(name, "hold_audio_interruption_period"),
				}},
				Check: resource.TestCheckResourceAttr(name, "queue.hold_audio_interruption_mode", "Periodically"),
			},
			{
				Config: config("transfer_mode                = \"Rotating\"\n    hold_time                    = 240\n" +
					"    hold_audio_interruption_mode = \"Periodically\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionNoop),
				}},
				Check: resource.TestCheckResourceAttr(name, "queue.hold_audio_interruption_period", "30"),
			},
		},
	})
}

func TestAnsweringRuleOmittedQueueFieldsPlanAsNull(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_answering_rule.lunch"
	config := func(ruleName string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_answering_rule" "lunch" {
  extension_id         = "2001"
  name                 = %q
  call_handling_action = "AgentQueue"
  callers              = [{ caller_id = "+15555550177" }]
  queue = {
    transfer_mode = "Rotating"
  }
}`, ruleName)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: config("Lunch"),
				Check:  resource.TestCheckNoResourceAttr(name, "queue.no_answer_action"),
			},
			{
				Config: config("Lunch break"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(name, plancheck.ResourceActionUpdate),
					plannedNull(name, "no_answer_action"),
					plannedNull(name, "hold_audio_interruption_period"),
					plannedNull(name, "agent_timeout"),
				}},
			},
			{
				ResourceName: name, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(st *terraform.State) (string, error) {
					id, err := stateID(st, name)
					return "2001/" + id, err
				},
			},
			{Config: config("Lunch break"), PlanOnly: true},
		},
	})
}

func TestCallRecordingBlockAddedLaterTakesServerValues(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_call_recording_settings.account"
	config := func(blocks string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_call_recording_settings" "account" {
  %s
}`, blocks)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config(`on_demand = { enabled = true }`)},
			{
				Config: config("on_demand = { enabled = true }\n  automatic = { enabled = true }"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "automatic.enabled", "true"),
					resource.TestCheckResourceAttrSet(name, "automatic.allow_mute"),
				),
			},
			{Config: config("on_demand = { enabled = true }\n  automatic = { enabled = true }"), PlanOnly: true},
		},
	})
}

func TestKeepPlannedPrefersKnownPlannedValues(t *testing.T) {
	type inner struct {
		Kept    types.String
		Filled  types.Int64
		Cleared types.Bool
	}
	type model struct {
		ID    types.String
		Block *inner
		Gone  *inner
		Items []inner
	}
	planned := model{
		ID:    types.StringUnknown(),
		Block: &inner{Kept: types.StringValue("planned"), Filled: types.Int64Unknown(), Cleared: types.BoolNull()},
		Items: []inner{{Kept: types.StringValue("first"), Filled: types.Int64Unknown()}, {Kept: types.StringValue("second")}},
	}
	result := model{
		ID:    types.StringValue("42"),
		Block: &inner{Kept: types.StringValue("from api"), Filled: types.Int64Value(7), Cleared: types.BoolValue(true)},
		Gone:  &inner{Kept: types.StringValue("stray")},
		Items: []inner{{Kept: types.StringValue("api first"), Filled: types.Int64Value(1)}},
	}
	keepPlanned(&planned, &result)
	got := fmt.Sprint(result.ID, result.Block.Kept, result.Block.Filled, result.Block.Cleared, result.Gone == nil,
		len(result.Items), result.Items[0].Kept, result.Items[0].Filled, result.Items[1].Kept, result.Items[1].Filled)
	want := `"42" "planned" 7 <null> true 2 "first" 1 "second" <null>`
	if got != want {
		t.Fatalf("keepPlanned result = %s, want %s", got, want)
	}
}

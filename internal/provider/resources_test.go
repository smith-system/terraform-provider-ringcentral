package provider

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/smith-system/terraform-provider-ringcentral/internal/rcmock"
)

func lastBody(s *rcmock.Server, method, suffix string) (map[string]any, error) {
	calls := s.Find(method, suffix)
	if len(calls) == 0 {
		return nil, fmt.Errorf("no %s call ending in %s", method, suffix)
	}
	body := map[string]any{}
	if err := json.Unmarshal([]byte(calls[len(calls)-1].Body), &body); err != nil {
		return nil, err
	}
	return body, nil
}

func stateID(st *terraform.State, name string) (string, error) {
	rs, ok := st.RootModule().Resources[name]
	if !ok {
		return "", fmt.Errorf("%s is not in state", name)
	}
	return rs.Primary.ID, nil
}

func TestCallQueueResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_call_queue.sales"
	config := func(queueName, members, timer string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_call_queue" "sales" {
  name                   = %q
  extension_number       = "250"
  email                  = "sales@example.com"
  editable_member_status = true
  alert_timer            = %s
  member_extension_ids   = %s
  service_level_settings = {
    sla_goal              = 80
    sla_threshold_seconds = 20
  }
}`, queueName, timer, members)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.HasExtension(id) {
				return fmt.Errorf("queue %s still exists after destroy", id)
			}
			return expect("delete calls", len(s.Find("DELETE", "/extension/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("Sales Queue", `["1001", "1002"]`, "15"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Sales Queue"),
					resource.TestCheckResourceAttr(name, "extension_number", "250"),
					resource.TestCheckResourceAttr(name, "status", "NotActivated"),
					resource.TestCheckResourceAttr(name, "site_id", "main-site"),
					resource.TestCheckResourceAttr(name, "alert_timer", "15"),
					resource.TestCheckResourceAttr(name, "member_extension_ids.#", "2"),
					resource.TestCheckResourceAttr(name, "service_level_settings.sla_goal", "80"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						created, err := lastBody(s, "POST", "/account/~/extension")
						if err != nil {
							return err
						}
						contact, _ := created["contact"].(map[string]any)
						if created["type"] != "Department" || contact["firstName"] != "Sales Queue" || contact["email"] != "sales@example.com" {
							return fmt.Errorf("unexpected create body: %v", created)
						}
						return expect("members", s.Members(id), "[1001 1002]")
					},
				),
			},
			{
				Config: config("Sales Team", `["1002"]`, "30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Sales Team"),
					resource.TestCheckResourceAttr(name, "alert_timer", "30"),
					func(*terraform.State) error {
						assign, err := lastBody(s, "POST", "/bulk-assign")
						if err != nil {
							return err
						}
						if fmt.Sprint(assign["removedExtensionIds"]) != "[1001]" || assign["addedExtensionIds"] != nil {
							return fmt.Errorf("unexpected bulk-assign body: %v", assign)
						}
						return expect("members", s.Members(id), "[1002]")
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"service_level_settings"}},
			{
				Config: config("Sales Team", `[]`, "30"),
				Check: check(func() error {
					return expect("members", s.Members(id), "[]")
				}),
			},
		},
	})
}

func TestCallQueueImportBlockAdoptsExistingQueue(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
import {
  to = ringcentral_call_queue.support
  id = "2001"
}
resource "ringcentral_call_queue" "support" {
  name = "Support Queue"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ringcentral_call_queue.support", "extension_number", "201"),
				resource.TestCheckResourceAttr("ringcentral_call_queue.support", "email", "support@example.com"),
				resource.TestCheckResourceAttr("ringcentral_call_queue.support", "alert_timer", "30"),
				resource.TestCheckNoResourceAttr("ringcentral_call_queue.support", "member_extension_ids.#"),
				check(func() error {
					if err := expect("members", s.Members("2001"), "[1001]"); err != nil {
						return err
					}
					return expect("create calls", len(s.Find("POST", "/account/~/extension")), 0)
				}),
			),
		}},
	})
}

func TestIVRMenuResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_ivr_menu.main"
	config := func(text, extra string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_ivr_menu" "main" {
  name             = "After Hours Menu"
  extension_number = "350"
  prompt = {
    mode = "TextToSpeech"
    text = %q
  }
  actions = [
    { input = "1", action = "Connect", extension_id = "2001" },
    { input = "2", action = "Transfer", phone_number = "+15555550199" },%s
  ]
}`, text, extra)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if _, _, menus := s.Count(); menus != 1 {
				return fmt.Errorf("menus after destroy = %d, want only the seeded one", menus)
			}
			return expect("delete calls", len(s.Find("DELETE", "/extension/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("We are closed.", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "site_id", "main-site"),
					resource.TestCheckResourceAttr(name, "actions.#", "2"),
					resource.TestCheckNoResourceAttr(name, "prompt.language_id"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						body, err := lastBody(s, "POST", "/ivr-menus")
						if err != nil {
							return err
						}
						prompt, _ := body["prompt"].(map[string]any)
						return expect("prompt", fmt.Sprint(prompt["mode"], "/", prompt["text"]), "TextToSpeech/We are closed.")
					},
				),
			},
			{
				Config: config("We are closed today.", `
    { input = "Star", action = "Repeat" },`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "actions.#", "3"),
					resource.TestCheckResourceAttr(name, "prompt.text", "We are closed today."),
					func(*terraform.State) error {
						body, err := lastBody(s, "PUT", "/ivr-menus/"+id)
						if err != nil {
							return err
						}
						actions, _ := body["actions"].([]any)
						return expect("actions sent", len(actions), 3)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestBusinessHoursResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	config := func(friday string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_business_hours" "company" {
  weekly_ranges = {
    monday = [{ from = "08:00", to = "12:00" }, { from = "13:00", to = "17:00" }]
    friday = [{ from = "08:00", to = %q }]
  }
}
resource "ringcentral_business_hours" "queue" {
  extension_id = "2001"
}`, friday)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			for _, r := range s.Writes() {
				if r.Method == "DELETE" {
					return fmt.Errorf("destroy must not call the API, saw %s %s", r.Method, r.Path)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config("15:00"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("ringcentral_business_hours.company", "id", "company"),
					resource.TestCheckResourceAttr("ringcentral_business_hours.company", "weekly_ranges.monday.#", "2"),
					resource.TestCheckResourceAttr("ringcentral_business_hours.queue", "id", "2001"),
					resource.TestCheckNoResourceAttr("ringcentral_business_hours.queue", "weekly_ranges.%"),
					func(*terraform.State) error {
						body, err := lastBody(s, "PUT", "/extension/2001/business-hours")
						if err != nil {
							return err
						}
						return expect("24/7 body", fmt.Sprint(body), "map[schedule:map[]]")
					},
				),
			},
			{
				Config: config("16:30"),
				Check:  resource.TestCheckResourceAttr("ringcentral_business_hours.company", "weekly_ranges.friday.0.to", "16:30"),
			},
			{ResourceName: "ringcentral_business_hours.company", ImportState: true, ImportStateVerify: true},
			{ResourceName: "ringcentral_business_hours.queue", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestCompanyAnsweringRuleResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_company_answering_rule.holiday"
	full := providerBlock(s) + `
resource "ringcentral_company_answering_rule" "holiday" {
  name                 = "Holiday"
  call_handling_action = "Bypass"
  bypass_extension_id  = "3001"
  called_numbers       = ["+15555550100"]
  callers              = [{ caller_id = "+15555550142", name = "Vendor" }]
  schedule = {
    ranges = [{ from = "2030-12-24T00:00:00", to = "2030-12-26T00:00:00" }]
  }
}`
	plain := providerBlock(s) + `
resource "ringcentral_company_answering_rule" "holiday" {
  name                 = "Holiday closed"
  enabled              = false
  call_handling_action = "Disconnect"
}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			_, rules, _ := s.Count()
			return expect("company rules after destroy", rules, 0)
		},
		Steps: []resource.TestStep{
			{
				Config: full,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttr(name, "schedule.ranges.0.from", "2030-12-24T00:00:00"),
					func(*terraform.State) error {
						body, err := lastBody(s, "POST", "/account/~/answering-rule")
						if err != nil {
							return err
						}
						ext, _ := body["extension"].(map[string]any)
						return expect("create", fmt.Sprint(body["type"], "/", body["callHandlingAction"], "/", ext["id"]), "Custom/Bypass/3001")
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: plain,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "enabled", "false"),
					resource.TestCheckNoResourceAttr(name, "schedule.%"),
					resource.TestCheckNoResourceAttr(name, "callers.#"),
					func(*terraform.State) error {
						calls := s.Find("PUT", "")
						body := calls[len(calls)-1].Body
						for _, want := range []string{`"callers":[]`, `"calledNumbers":[]`, `"schedule":{}`, `"enabled":false`} {
							if !strings.Contains(body, want) {
								return fmt.Errorf("update body %s lacks %s", body, want)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAnsweringRuleResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_answering_rule.vip"
	config := func(action, target string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_answering_rule" "vip" {
  extension_id         = "1001"
  name                 = "VIP callers"
  call_handling_action = %q
  %s
  callers = [{ caller_id = "+15555550177" }]
  schedule = {
    weekly_ranges = {
      saturday = [{ from = "10:00", to = "14:00" }]
    }
  }
}`, action, target)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{
				Config: config("TransferToExtension", `transfer_extension_id = "1002"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "screening", "Off"),
					resource.TestCheckResourceAttr(name, "schedule.weekly_ranges.saturday.0.to", "14:00"),
					func(*terraform.State) error {
						body, err := lastBody(s, "POST", "/extension/1001/answering-rule")
						if err != nil {
							return err
						}
						transfer, _ := body["transfer"].(map[string]any)
						return expect("transfer", fmt.Sprint(transfer["extension"]), "map[id:1002]")
					},
				),
			},
			{
				ResourceName: name, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(st *terraform.State) (string, error) {
					id, err := stateID(st, name)
					return "1001/" + id, err
				},
			},
			{
				Config: config("UnconditionalForwarding", `forwarding_number = "+15555550188"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "forwarding_number", "+15555550188"),
					resource.TestCheckNoResourceAttr(name, "transfer_extension_id"),
				),
			},
		},
	})
}

func TestAnsweringRuleRejectsUnknownAction(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_answering_rule" "bad" {
  extension_id         = "1001"
  name                 = "Bad"
  call_handling_action = "Shout"
}`,
			ExpectError: regexp.MustCompile(`call_handling_action value must be one of`),
		}},
	})
}

func TestUserRoleResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_user_role.auditor"
	config := func(permissions string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_user_role" "auditor" {
  display_name   = "Call Auditor"
  description    = "Reads call logs and recordings"
  permission_ids = %s
}`, permissions)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			roles, _, _ := s.Count()
			return expect("roles after destroy", roles, 2)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`["ReadCallLog"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(name, "id"),
					resource.TestCheckResourceAttr(name, "scope", "Account"),
					resource.TestCheckResourceAttr(name, "site_compatible", "false"),
					resource.TestCheckResourceAttr(name, "effective_permission_ids.#", "1"),
				),
			},
			{
				Config: config(`["ReadCallLog", "ReadCallRecordings"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "permission_ids.#", "2"),
					func(*terraform.State) error {
						calls := s.Find("PUT", "")
						return expect("permissions sent", strings.Count(calls[len(calls)-1].Body, `"id"`), 2)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestExtensionResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_extension.jordan"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_extension" "jordan" {
  id = "1002"
  %s
}`, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if !s.HasExtension("1002") {
				return fmt.Errorf("the extension was deleted")
			}
			return expect("delete calls", len(s.Find("DELETE", "")), 0)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`job_title = "Team Lead"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "first_name", "Jordan"),
					resource.TestCheckResourceAttr(name, "email", "jordan@example.com"),
					resource.TestCheckResourceAttr(name, "status", "Enabled"),
					resource.TestCheckResourceAttr(name, "type", "User"),
					func(*terraform.State) error {
						calls := s.Find("PUT", "/extension/1002")
						if len(calls) != 1 {
							return fmt.Errorf("PUT calls = %d, want 1", len(calls))
						}
						return expect("adopt body", calls[0].Body, `{"contact":{"jobTitle":"Team Lead"}}`)
					},
				),
			},
			{
				Config: config(`
  job_title = "Team Lead"
  last_name = "Rivers"
  status    = "Disabled"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Jordan Rivers"),
					resource.TestCheckResourceAttr(name, "status", "Disabled"),
					func(*terraform.State) error {
						calls := s.Find("PUT", "/extension/1002")
						return expect("update body", calls[len(calls)-1].Body, `{"status":"Disabled","contact":{"lastName":"Rivers"}}`)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestExtensionResourceDoesNotCreate(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_extension" "ghost" {
  id         = "424242"
  first_name = "Nobody"
}`,
			ExpectError: regexp.MustCompile(`RingCentral extension not found`),
		}},
	})
}

func TestResourceForbiddenWriteIsExplained(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("POST", "/restapi/v1.0/account/~/user-role")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_user_role" "denied" {
  display_name   = "Denied"
  permission_ids = ["ReadCallLog"]
}`,
			ExpectError: regexp.MustCompile(`(?s)Unable to create the RingCentral user role.*"RoleManagement"`),
		}},
	})
}

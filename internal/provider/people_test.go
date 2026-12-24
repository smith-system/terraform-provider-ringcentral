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

func lastRawBody(s *rcmock.Server, method, suffix string) (string, error) {
	calls := s.Find(method, suffix)
	if len(calls) == 0 {
		return "", fmt.Errorf("no %s call ending in %s", method, suffix)
	}
	return calls[len(calls)-1].Body, nil
}

func expectBody(s *rcmock.Server, method, suffix, want string) error {
	got, err := lastRawBody(s, method, suffix)
	if err != nil {
		return err
	}
	return expect(method+" "+suffix+" body", got, want)
}

func expectContains(what, got, want string) error {
	if !strings.Contains(got, want) {
		return fmt.Errorf("%s = %s, want it to contain %s", what, got, want)
	}
	return nil
}

func TestUserResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_user.casey"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_user" "casey" {
  first_name       = "Casey"
  email            = "casey.reed@example.com"
  extension_number = "150"
  job_title        = "Dispatcher"
  %s
}`, settings)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if !s.HasExtension(id) {
				return fmt.Errorf("user %s was deleted although allow_delete is false", id)
			}
			if err := expect("delete calls", len(s.Find("DELETE", "")), 0); err != nil {
				return err
			}
			if err := expectBody(s, "PUT", "/extension/"+id, `{"status":"Disabled"}`); err != nil {
				return err
			}
			return expectContains("user after destroy", s.Extension(id), `"status":"Disabled"`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`last_name = "Reed"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Casey Reed"),
					resource.TestCheckResourceAttr(name, "status", "NotActivated"),
					resource.TestCheckResourceAttr(name, "site_id", "main-site"),
					resource.TestCheckResourceAttr(name, "allow_delete", "false"),
					resource.TestCheckResourceAttr(name, "keep_phone_numbers", "true"),
					resource.TestCheckResourceAttr(name, "keep_phone_lines", "false"),
					resource.TestCheckNoResourceAttr(name, "department"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						return expectBody(s, "POST", "/account/~/extension", `{"extensionNumber":"150","type":"User",`+
							`"contact":{"firstName":"Casey","lastName":"Reed","jobTitle":"Dispatcher","email":"casey.reed@example.com"}}`)
					},
				),
			},
			{
				Config: config(`
  last_name    = "Reed-Lane"
  status       = "Enabled"
  mobile_phone = "+15555550142"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Casey Reed-Lane"),
					resource.TestCheckResourceAttr(name, "status", "Enabled"),
					resource.TestCheckResourceAttr(name, "job_title", "Dispatcher"),
					func(*terraform.State) error {
						return expectBody(s, "PUT", "/extension/"+id,
							`{"status":"Enabled","contact":{"lastName":"Reed-Lane","mobilePhone":"+15555550142"}}`)
					},
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestUserResourceDeletesWhenAllowed(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_user.temp"
	config := func(allow string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_user" "temp" {
  first_name         = "Morgan"
  last_name          = "Vale"
  email              = "morgan.vale@example.com"
  site_id            = "4001"
  allow_delete       = %s
  keep_phone_numbers = false
}`, allow)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.HasExtension(id) {
				return fmt.Errorf("user %s still exists after destroy", id)
			}
			calls := s.Find("DELETE", "/extension/"+id)
			if err := expect("delete calls", len(calls), 1); err != nil {
				return err
			}
			return expect("delete query", calls[0].Query, "savePhoneLines=false&savePhoneNumbers=false")
		},
		Steps: []resource.TestStep{
			{
				Config: config("false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "site_id", "4001"),
					resource.TestCheckResourceAttrSet(name, "extension_number"),
					func(st *terraform.State) (err error) {
						id, err = stateID(st, name)
						return err
					},
				),
			},
			{
				Config: config("true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "allow_delete", "true"),
					check(func() error { return expect("writes for a guard change", len(s.Find("PUT", "")), 0) }),
				),
			},
		},
	})
}

func TestUserResourceNeedsFreeLicence(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.SetFreeUserLicences(0)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_user" "extra" {
  first_name = "Quinn"
  last_name  = "Hale"
  email      = "quinn.hale@example.com"
}`,
			ExpectError: regexp.MustCompile(`(?s)Unable to create the RingCentral user.*MOCK-LICENCE`),
		}},
	})
}

func TestUserResourceImportRejectsOtherExtensionTypes(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
import {
  to = ringcentral_user.queue
  id = "2001"
}
resource "ringcentral_user" "queue" {
  first_name = "Support"
  last_name  = "Queue"
  email      = "support@example.com"
}`,
			ExpectError: regexp.MustCompile(`Not a user extension`),
		}},
	})
}

func TestExtensionRolesResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_extension_roles.jordan"
	config := func(roles string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_extension_roles" "jordan" {
  extension_id = "1002"
  role_ids     = %s
}`, roles)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("role writes", len(s.Find("PUT", "/assigned-role")), 2); err != nil {
				return err
			}
			if err := expect("delete calls", len(s.Find("DELETE", "")), 0); err != nil {
				return err
			}
			return expectContains("roles after destroy", s.Object("assigned-roles", "1002"), `"id":"1"`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`["9001", "1"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "1002"),
					resource.TestCheckResourceAttr(name, "role_ids.#", "2"),
					check(func() error {
						return expectBody(s, "PUT", "/extension/1002/assigned-role", `{"records":[{"id":"1"},{"id":"9001"}]}`)
					}),
				),
			},
			{
				Config: config(`["1"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "role_ids.#", "1"),
					check(func() error {
						return expectBody(s, "PUT", "/extension/1002/assigned-role", `{"records":[{"id":"1"}]}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestExtensionRolesResourceGuards(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("PUT", "/restapi/v1.0/account/~/extension/1003/assigned-role")
	config := func(extension, roles string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_extension_roles" "bad" {
  extension_id = %q
  role_ids     = %s
}`, extension, roles)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config("1002", `[]`), ExpectError: regexp.MustCompile(`(?s)role_ids.*at\s+least\s+1`)},
			{Config: config("424242", `["1"]`), ExpectError: regexp.MustCompile(`RingCentral extension not found`)},
			{
				Config:      config("1003", `["1"]`),
				ExpectError: regexp.MustCompile(`(?s)Unable to assign the roles of the RingCentral user.*"RoleManagement"`),
			},
		},
	})
}

func TestCallerIDResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_caller_id.avery"
	config := func(ringOut string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_caller_id" "avery" {
  extension_id = "1001"
  by_feature = {
    RingOut   = %s
    MobileApp = { type = "Blocked" }
  }
  by_device = {
    "8001" = { type = "PhoneNumber", phone_number_id = "7002" }
  }
  extension_name_for_outbound_calls = true
}`, ringOut)
	}
	const shown = `"callerId":{"type":"PhoneNumber","phoneInfo":{"id":"7002"}}`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("caller ID writes", len(s.Writes()), 2); err != nil {
				return err
			}
			return expectContains("caller ID after destroy", s.Object("caller-id", "1001"), `"type":"CurrentLocation"`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`{ type = "PhoneNumber", phone_number_id = "7002" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "1001"),
					resource.TestCheckResourceAttr(name, "by_feature.%", "2"),
					resource.TestCheckResourceAttr(name, "by_feature.RingOut.phone_number_id", "7002"),
					resource.TestCheckNoResourceAttr(name, "by_feature.MobileApp.phone_number_id"),
					resource.TestCheckResourceAttr(name, "extension_number_for_internal_calls", "true"),
					check(func() error {
						return expectBody(s, "PUT", "/extension/1001/caller-id", `{"byDevice":[{"device":{"id":"8001"},`+shown+`}],`+
							`"byFeature":[{"feature":"MobileApp","callerId":{"type":"Blocked"}},{"feature":"RingOut",`+shown+`}],`+
							`"extensionNameForOutboundCalls":true}`)
					}),
				),
			},
			{
				Config: config(`{ type = "CurrentLocation" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "by_feature.RingOut.type", "CurrentLocation"),
					resource.TestCheckNoResourceAttr(name, "by_feature.RingOut.phone_number_id"),
					check(func() error {
						return expectBody(s, "PUT", "/extension/1001/caller-id",
							`{"byFeature":[{"feature":"RingOut","callerId":{"type":"CurrentLocation"}}]}`)
					}),
				),
			},
			{
				ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"by_feature"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if err := expect("imported features", states[0].Attributes["by_feature.%"], "9"); err != nil {
						return err
					}
					return expect("imported RingMe number", states[0].Attributes["by_feature.RingMe.phone_number_id"], "7001")
				},
			},
		},
	})
}

func TestCallerIDResourceAdoptsWithoutWriting(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_caller_id.queue"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_caller_id" "queue" {
  extension_id = "2001"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr(name, "by_feature.%"),
				resource.TestCheckNoResourceAttr(name, "by_device.%"),
				resource.TestCheckResourceAttr(name, "extension_name_for_outbound_calls", "false"),
				check(func() error { return expect("writes", len(s.Writes()), 0) }),
			),
		}},
	})
}

func TestCallerIDResourceValidation(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	config := func(feature, kind string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_caller_id" "bad" {
  extension_id = "1001"
  by_feature = {
    %s = { type = %q }
  }
}`, feature, kind)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config("MobileApp", "CurrentLocation"), ExpectError: regexp.MustCompile(`Invalid caller ID type`)},
			{Config: config("Pager", "Blocked"), ExpectError: regexp.MustCompile(`(?s)by_feature.*must\s+be\s+one\s+of`)},
			{Config: config("RingOut", "Hidden"), ExpectError: regexp.MustCompile(`(?s)type.*must\s+be\s+one\s+of`)},
		},
	})
}

func TestPhoneNumberAssignmentResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.AddPhoneNumber("7101", "+15555550110")
	const name = "ringcentral_phone_number_assignment.direct"
	config := func(settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_phone_number_assignment" "direct" {
  phone_number_id = "7101"
  %s
}`, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			for _, r := range s.Writes() {
				if r.Method != "PATCH" {
					return fmt.Errorf("unexpected write %s %s", r.Method, r.Path)
				}
			}
			if err := expect("assign calls", len(s.Find("PATCH", "/phone-numbers/7101")), 2); err != nil {
				return err
			}
			return expectContains("number after destroy", s.Object("phone-numbers", "7101"), `"extension":{"extensionNumber":"103","id":"1003"}`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`extension_id = "1002"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "7101"),
					resource.TestCheckResourceAttr(name, "phone_number", "+15555550110"),
					resource.TestCheckResourceAttr(name, "usage_type", "DirectNumber"),
					resource.TestCheckResourceAttr(name, "type", "VoiceFax"),
					resource.TestCheckResourceAttr(name, "toll_type", "Toll"),
					resource.TestCheckResourceAttr(name, "status", "Normal"),
					resource.TestCheckResourceAttr(name, "allow_reassign", "false"),
					check(func() error {
						return expectBody(s, "PATCH", "/phone-numbers/7101", `{"usageType":"DirectNumber","extension":{"id":"1002"}}`)
					}),
				),
			},
			{
				Config: config(`
  extension_id = "1003"
  type         = "VoiceOnly"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "extension_id", "1003"),
					resource.TestCheckResourceAttr(name, "type", "VoiceOnly"),
					check(func() error {
						for _, read := range s.Find("GET", "/accounts/~/phone-numbers") {
							if err := expect("list query", read.Query, "perPage=1000"); err != nil {
								return err
							}
						}
						return expectBody(s, "PATCH", "/phone-numbers/7101",
							`{"type":"VoiceOnly","usageType":"DirectNumber","extension":{"id":"1003"}}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestPhoneNumberAssignmentGuardsReassignment(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_phone_number_assignment.moved"
	config := func(number, settings string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_phone_number_assignment" "moved" {
  phone_number_id = %q
  extension_id    = "1002"
  %s
}`, number, settings)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config("7002", ""), ExpectError: regexp.MustCompile(`Phone number is assigned to another extension`)},
			{Config: config("7001", ""), ExpectError: regexp.MustCompile(`Phone number is the main company number`)},
			{Config: config("424242", ""), ExpectError: regexp.MustCompile(`RingCentral phone number not found`)},
			{
				Config: config("7002", `allow_reassign = true`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "extension_id", "1002"),
					check(func() error {
						if err := expect("assign calls", len(s.Find("PATCH", "")), 1); err != nil {
							return err
						}
						if len(s.Find("GET", "/account/~/phone-number/7002")) == 0 {
							return fmt.Errorf("the holder of the number was not checked before the move")
						}
						return expectContains("moved number", s.Object("phone-numbers", "7002"), `"id":"1002"`)
					}),
				),
			},
		},
	})
}

func TestPhoneNumberAssignmentChecksTheHolderBeforeMoving(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.AddPhoneNumber("7101", "+15555550110")
	s.FreezePhoneNumberList()
	s.MovePhoneNumber("7101", "1003")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_phone_number_assignment" "stale" {
  phone_number_id = "7101"
  extension_id    = "1002"
}`,
			ExpectError: regexp.MustCompile(`Phone number is assigned to another extension`),
		}},
	})
	if err := expect("writes", len(s.Writes()), 0); err != nil {
		t.Fatal(err)
	}
}

func phoneNumberListReads(t *testing.T, assignments int, withDataSources bool) int {
	t.Helper()
	s := newMock(t)
	config := providerBlock(s)
	if withDataSources {
		config += `
data "ringcentral_phone_numbers" "all" {}
data "ringcentral_phone_numbers" "direct" {
  usage_types = ["DirectNumber"]
}`
	}
	for i := range assignments {
		s.AddPhoneNumber(fmt.Sprintf("72%02d", i), fmt.Sprintf("+155555502%02d", i))
		config += fmt.Sprintf(`
resource "ringcentral_phone_number_assignment" "n%d" {
  phone_number_id = "72%02d"
  extension_id    = "1002"
}`, i, i)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: check(func() error {
				return expect("assign calls", len(s.Find("PATCH", "")), assignments)
			})},
			{Config: config, PlanOnly: true},
		},
	})
	for _, read := range s.Find("GET", "/accounts/~/phone-numbers") {
		if read.Query != "perPage=1000" {
			t.Fatalf("unexpected list query %q", read.Query)
		}
	}
	return len(s.Find("GET", "/accounts/~/phone-numbers"))
}

func TestPhoneNumberAssignmentsShareOneListRead(t *testing.T) {
	t.Parallel()
	for _, withDataSources := range []bool{false, true} {
		one := phoneNumberListReads(t, 1, withDataSources)
		many := phoneNumberListReads(t, 12, withDataSources)
		if one == 0 || many != one {
			t.Fatalf("list reads with data sources %v: %d for 1 assignment, %d for 12; want the same", withDataSources, one, many)
		}
	}
}

func TestPhoneNumberAssignmentAdoptsExistingAssignment(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_phone_number_assignment.avery"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_phone_number_assignment" "avery" {
  phone_number_id = "7002"
  extension_id    = "1001"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "phone_number", "+15555550101"),
				check(func() error { return expect("writes", len(s.Writes()), 0) }),
			),
		}},
	})
}

func TestPeopleImportBlocksAdoptExistingObjects(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
import {
  to = ringcentral_user.riley
  id = "1003"
}
resource "ringcentral_user" "riley" {
  first_name = "Riley"
  last_name  = "Park"
  email      = "riley@example.com"
}
import {
  to = ringcentral_caller_id.jordan
  id = "1002"
}
resource "ringcentral_caller_id" "jordan" {
  extension_id = "1002"
  by_feature = {
    RingOut = { type = "Blocked" }
  }
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("ringcentral_user.riley", "status", "Disabled"),
				resource.TestCheckResourceAttr("ringcentral_user.riley", "extension_number", "103"),
				resource.TestCheckResourceAttr("ringcentral_user.riley", "allow_delete", "false"),
				resource.TestCheckResourceAttr("ringcentral_caller_id.jordan", "by_feature.%", "1"),
				check(func() error {
					if err := expect("create calls", len(s.Find("POST", "")), 0); err != nil {
						return err
					}
					if err := expect("user writes", len(s.Find("PUT", "/extension/1003")), 0); err != nil {
						return err
					}
					if err := expectBody(s, "PUT", "/extension/1002/caller-id",
						`{"byFeature":[{"feature":"RingOut","callerId":{"type":"Blocked"}}]}`); err != nil {
						return err
					}
					return expectContains("unlisted feature", s.Object("caller-id", "1002"),
						`{"callerId":{"phoneInfo":{"id":"7001","phoneNumber":"+15555550100"},"type":"PhoneNumber"},"feature":"RingMe"}`)
				}),
			),
		}},
	})
}

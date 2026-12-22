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

// structureSent returns one nested value of the last request body with the given method and path suffix.
func structureSent(s *rcmock.Server, method, suffix string, keys ...string) (any, error) {
	body, err := lastBody(s, method, suffix)
	if err != nil {
		return nil, err
	}
	var value any = body
	for _, key := range keys {
		object, _ := value.(map[string]any)
		value = object[key]
	}
	return value, nil
}

// structureExpectSent compares nested values of the last matching request body, given as key path and wanted text.
func structureExpectSent(s *rcmock.Server, method, suffix string, want map[string]string) error {
	for keys, wanted := range want {
		got, err := structureSent(s, method, suffix, strings.Split(keys, ".")...)
		if err != nil {
			return err
		}
		if err := expect(method+" "+suffix+" "+keys, got, wanted); err != nil {
			return err
		}
	}
	return nil
}

func TestSiteResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_site.branch"
	config := func(siteName, callerID, code string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_site" "branch" {
  name             = %q
  extension_number = "45"
  caller_id_name   = %q
  email            = "riverside@example.com"
  code             = %q
  timezone_id      = "58"
  time_format      = "24h"
  business_address = {
    street  = "200 Example Avenue"
    city    = "Riverside"
    state   = "CA"
    zip     = "92501"
    country = "United States"
  }
  ivr = {
    top_menu_id = "3001"
  }
}`, siteName, callerID, code)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.Object("sites", id) != "" || s.Object("sites", "4001") == "" {
				return fmt.Errorf("site %s still exists after destroy, or the seeded site is gone", id)
			}
			return expect("delete calls", len(s.Find("DELETE", "/sites/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("Riverside Office", "RIVERSIDE", "RIV"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "extension_number", "45"),
					resource.TestCheckResourceAttr(name, "home_country_id", "1"),
					resource.TestCheckResourceAttr(name, "language_id", "1033"),
					resource.TestCheckResourceAttr(name, "timezone_id", "58"),
					resource.TestCheckResourceAttr(name, "business_address.zip", "92501"),
					resource.TestCheckResourceAttr(name, "ivr.top_menu_id", "3001"),
					resource.TestCheckNoResourceAttr(name, "operator_extension_id"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						if err := structureExpectSent(s, "POST", "/account/~/sites", map[string]string{
							"name": "Riverside Office", "extensionNumber": "45", "callerIdName": "RIVERSIDE", "code": "RIV",
							"email": "riverside@example.com", "businessAddress.city": "Riverside", "businessAddress.state": "CA",
							"regionalSettings.timezone.id": "58", "regionalSettings.timeFormat": "24h",
							"regionalSettings.homeCountry": "<nil>", "operator": "<nil>",
						}); err != nil {
							return err
						}
						if err := structureExpectSent(s, "PUT", "/sites/"+id+"/ivr", map[string]string{"topMenu.id": "3001", "actions": "<nil>"}); err != nil {
							return err
						}
						return expect("stored IVR", s.Object("site-ivr", id), `{"topMenu":{"id":"3001","name":"Main Menu"}}`)
					},
				),
			},
			{
				Config: config("Riverside Branch", "RIVER BRANCH", "RIV"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Riverside Branch"),
					resource.TestCheckResourceAttr(name, "caller_id_name", "RIVER BRANCH"),
					check(func() error {
						return structureExpectSent(s, "PUT", "/sites/"+id, map[string]string{
							"name": "Riverside Branch", "callerIdName": "RIVER BRANCH", "code": "<nil>",
							"regionalSettings.homeCountry.id": "1", "businessAddress.street": "200 Example Avenue",
						})
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config:      config("Riverside Branch", "RIVER BRANCH", "RVS"),
				ExpectError: regexp.MustCompile(`Site code cannot be changed`),
			},
		},
	})
}

func TestSiteImportBlockLeavesUnsetBlocksAlone(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_site.springfield"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
import {
  to = ringcentral_site.springfield
  id = "4001"
}
resource "ringcentral_site" "springfield" {
  name = "Springfield Office"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "code", "SPR"),
				resource.TestCheckResourceAttr(name, "operator_extension_id", "1001"),
				resource.TestCheckNoResourceAttr(name, "business_address.city"),
				resource.TestCheckNoResourceAttr(name, "ivr.top_menu_id"),
				check(func() error {
					if err := expect("IVR writes", len(s.Find("PUT", "/sites/4001/ivr")), 0); err != nil {
						return err
					}
					if err := structureExpectSent(s, "PUT", "/sites/4001", map[string]string{"businessAddress": "<nil>", "code": "<nil>"}); err != nil {
						return err
					}
					var site struct{ BusinessAddress struct{ City string } }
					if err := json.Unmarshal([]byte(s.Object("sites", "4001")), &site); err != nil {
						return err
					}
					return expect("stored city", site.BusinessAddress.City, "Springfield")
				}),
			),
		}},
	})
}

func TestSiteForbiddenCreateIsExplained(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("POST", "/restapi/v1.0/account/~/sites")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_site" "denied" {
  name = "Denied"
}`,
			ExpectError: regexp.MustCompile(`(?s)Unable to create the RingCentral site.*"EditAccounts"`),
		}},
	})
}

func TestCallMonitoringGroupResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.SetPageSize(1)
	const name = "ringcentral_call_monitoring_group.floor"
	config := func(groupName, members string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_call_monitoring_group" "floor" {
  name    = %q
  members = %s
}`, groupName, members)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.Object("monitoring-groups", id) != "" || s.Len("monitoring-groups") != 1 {
				return fmt.Errorf("group %s still exists after destroy, or the seeded group is gone", id)
			}
			return expect("delete calls", len(s.Find("DELETE", "/call-monitoring-groups/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("Sales Floor", `[
    { extension_id = "1001", permissions = ["Monitoring"] },
    { extension_id = "1002", permissions = ["Monitored"] },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "members.#", "2"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						if err := structureExpectSent(s, "POST", "/call-monitoring-groups", map[string]string{"name": "Sales Floor"}); err != nil {
							return err
						}
						if err := structureExpectSent(s, "POST", "/bulk-assign", map[string]string{
							"addedExtensions":   "[map[id:1001 permissions:[Monitoring]] map[id:1002 permissions:[Monitored]]]",
							"updatedExtensions": "<nil>", "removedExtensions": "<nil>",
						}); err != nil {
							return err
						}
						return expect("members", s.Object("monitoring-members", id), `{"1001":["Monitoring"],"1002":["Monitored"]}`)
					},
				),
			},
			{
				Config: config("Sales Coaching", `[
    { extension_id = "1001", permissions = ["Monitoring", "Monitored"] },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Sales Coaching"),
					check(func() error {
						if err := structureExpectSent(s, "PUT", "/call-monitoring-groups/"+id, map[string]string{"name": "Sales Coaching"}); err != nil {
							return err
						}
						if err := structureExpectSent(s, "POST", "/bulk-assign", map[string]string{
							"addedExtensions":   "<nil>",
							"updatedExtensions": "[map[id:1001 permissions:[Monitored Monitoring]]]",
							"removedExtensions": "[map[id:1002 permissions:[]]]",
						}); err != nil {
							return err
						}
						return expect("members", s.Object("monitoring-members", id), `{"1001":["Monitored","Monitoring"]}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config("Sales Coaching", `[]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "members.#", "0"),
					check(func() error {
						if err := expect("rename calls", len(s.Find("PUT", "/call-monitoring-groups/"+id)), 1); err != nil {
							return err
						}
						return expect("members", s.Object("monitoring-members", id), `{}`)
					}),
				),
			},
		},
	})
}

func TestCallMonitoringGroupLeavesUnsetMembersAlone(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
import {
  to = ringcentral_call_monitoring_group.supervisors
  id = "9101"
}
resource "ringcentral_call_monitoring_group" "supervisors" {
  name = "Support Leads"
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr("ringcentral_call_monitoring_group.supervisors", "members.#"),
				check(func() error {
					if err := expect("bulk-assign calls", len(s.Find("POST", "/bulk-assign")), 0); err != nil {
						return err
					}
					if err := expect("group", s.Object("monitoring-groups", "9101"), `{"id":"9101","name":"Support Leads"}`); err != nil {
						return err
					}
					return expect("members", s.Object("monitoring-members", "9101"), `{"1001":["Monitoring"],"1002":["Monitored"]}`)
				}),
			),
		}},
	})
}

func TestCallMonitoringGroupRejectsDuplicateMember(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_call_monitoring_group" "bad" {
  name = "Bad"
  members = [
    { extension_id = "1001", permissions = ["Monitoring"] },
    { extension_id = "1001", permissions = ["Monitored"] },
  ]
}`,
			ExpectError: regexp.MustCompile(`Duplicate call monitoring group member`),
		}},
	})
}

func TestPagingGroupMembersResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.SetPageSize(1)
	const name = "ringcentral_paging_group_members.warehouse"
	config := func(lists string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_paging_group_members" "warehouse" {
  paging_group_id = "6001"
  %s
}`, lists)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := structureExpectSent(s, "POST", "/paging-only-groups/6001/bulk-assign", map[string]string{
				"removedUserIds": "[1002]", "removedDeviceIds": "[8001 8003]", "addedUserIds": "<nil>", "addedDeviceIds": "<nil>",
			}); err != nil {
				return err
			}
			return expect("group after destroy", s.Object("paging-groups", "6001"), `{"devices":[],"users":[]}`)
		},
		Steps: []resource.TestStep{
			{
				Config: config(`user_ids = ["1001", "1002"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "6001"),
					resource.TestCheckResourceAttr(name, "user_ids.#", "2"),
					resource.TestCheckNoResourceAttr(name, "device_ids.#"),
					check(func() error {
						if err := structureExpectSent(s, "POST", "/paging-only-groups/6001/bulk-assign", map[string]string{
							"addedUserIds": "[1001 1002]", "removedUserIds": "[1003]", "addedDeviceIds": "<nil>", "removedDeviceIds": "<nil>",
						}); err != nil {
							return err
						}
						if err := expect("device list calls", len(s.Find("GET", "/paging-only-groups/6001/devices")), 0); err != nil {
							return err
						}
						return expect("group", s.Object("paging-groups", "6001"), `{"devices":["8003"],"users":["1001","1002"]}`)
					}),
				),
			},
			{
				Config: config(`user_ids   = ["1002"]
  device_ids = ["8001", "8003"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "device_ids.#", "2"),
					check(func() error {
						if err := structureExpectSent(s, "POST", "/paging-only-groups/6001/bulk-assign", map[string]string{
							"addedUserIds": "<nil>", "removedUserIds": "[1001]", "addedDeviceIds": "[8001]", "removedDeviceIds": "<nil>",
						}); err != nil {
							return err
						}
						return expect("group", s.Object("paging-groups", "6001"), `{"devices":["8001","8003"],"users":["1002"]}`)
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestPagingGroupMembersLeavesUnmanagedListAlone(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			return expect("group after destroy", s.Object("paging-groups", "6001"), `{"devices":["8003"],"users":["1003"]}`)
		},
		Steps: []resource.TestStep{
			{
				Config: providerBlock(s) + `
resource "ringcentral_paging_group_members" "ghost" {
  paging_group_id = "424242"
  user_ids        = ["1001"]
}`,
				ExpectError: regexp.MustCompile(`RingCentral paging group not found`),
			},
			{
				Config: providerBlock(s) + `
resource "ringcentral_paging_group_members" "dock" {
  paging_group_id = "6001"
  device_ids      = ["8002"]
}`,
				Check: check(func() error {
					return expect("group", s.Object("paging-groups", "6001"), `{"devices":["8002"],"users":["1003"]}`)
				}),
			},
			{
				PreConfig: func() { s.SetStored("paging-groups", "6001", "devices", []any{"8002", "8003"}) },
				Config: providerBlock(s) + `
resource "ringcentral_paging_group_members" "dock" {
  paging_group_id = "6001"
  device_ids      = ["8003"]
}`,
				Check: check(func() error {
					return expect("group", s.Object("paging-groups", "6001"), `{"devices":["8003"],"users":["1003"]}`)
				}),
			},
			{
				Config: providerBlock(s) + `
resource "ringcentral_paging_group_members" "dock" {
  paging_group_id = "6001"
}`,
				Check: resource.TestCheckNoResourceAttr("ringcentral_paging_group_members.dock", "device_ids.#"),
			},
		},
	})
}

func TestEmergencyLocationResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_emergency_location.branch"
	config := func(locationName, street string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_emergency_location" "branch" {
  name = %q
  address = {
    street  = %q
    city    = "Riverside"
    state   = "CA"
    zip     = "92501"
    country = "United States"
  }
}`, locationName, street)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.Object("emergency-locations", id) != "" || s.Len("emergency-locations") != 1 {
				return fmt.Errorf("location %s still exists after destroy, or the seeded location is gone", id)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config("Riverside Office", "200 Example Avenue"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "address_status", "Provisioning"),
					resource.TestCheckResourceAttr(name, "usage_status", "Inactive"),
					resource.TestCheckResourceAttr(name, "site_id", "main-site"),
					resource.TestCheckResourceAttr(name, "address.street", "200 Example Avenue"),
					resource.TestCheckNoResourceAttr(name, "address.customer_name"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						return structureExpectSent(s, "POST", "/emergency-locations", map[string]string{
							"name": "Riverside Office", "site": "<nil>", "addressStatus": "<nil>", "visibility": "<nil>", "trusted": "<nil>",
							"address": "map[city:Riverside country:United States state:CA street:200 Example Avenue zip:92501]",
						})
					},
				),
			},
			{
				Config: config("Riverside Branch", "250 Example Avenue"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "Riverside Branch"),
					resource.TestCheckResourceAttr(name, "address.street", "250 Example Avenue"),
					check(func() error {
						return structureExpectSent(s, "PUT", "/emergency-locations/"+id, map[string]string{
							"name": "Riverside Branch", "site": "<nil>", "address.street": "250 Example Avenue", "address.city": "Riverside",
						})
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"address.street", "address_status"}},
			{
				PreConfig:   func() { s.SetStored("emergency-locations", id, "usageStatus", "Active") },
				Config:      config("Riverside Branch", "250 Example Avenue"),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)RingCentral did not delete the emergency location.*Restricted ELS-105`),
			},
			{
				PreConfig: func() { s.SetStored("emergency-locations", id, "usageStatus", "Inactive") },
				Config:    config("Riverside Branch", "250 Example Avenue"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "address_status", "Valid"),
					check(func() error { return expect("delete calls", len(s.Find("DELETE", "/emergency-locations/"+id)), 1) }),
				),
			},
		},
	})
}

func TestCustomFieldResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.SetPageSize(1)
	const name = "ringcentral_custom_field.badge"
	config := func(displayName string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_custom_field" "badge" {
  display_name = %q
}`, displayName)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.Object("custom-fields", id) != "" || s.Len("custom-fields") != 1 {
				return fmt.Errorf("field %s still exists after destroy, or the seeded field is gone", id)
			}
			return expect("delete calls", len(s.Find("DELETE", "/custom-fields/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("Badge Number"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "category", "User"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						return structureExpectSent(s, "POST", "/custom-fields", map[string]string{"category": "User", "displayName": "Badge Number"})
					},
				),
			},
			{
				Config: config("Badge ID"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "display_name", "Badge ID"),
					check(func() error {
						if err := structureExpectSent(s, "PUT", "/custom-fields/"+id, map[string]string{"category": "<nil>", "displayName": "Badge ID"}); err != nil {
							return err
						}
						return expect("field", s.Object("custom-fields", id), fmt.Sprintf(`{"category":"User","displayName":"Badge ID","id":%q}`, id))
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestCustomFieldRejectsUnknownCategory(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + `
resource "ringcentral_custom_field" "bad" {
  display_name = "Asset Tag"
  category     = "Device"
}`,
			ExpectError: regexp.MustCompile(`category value must be one of`),
		}},
	})
}

func TestMessageTemplateResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_message_template.late"
	config := func(text, extra string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_message_template" "late" {
  display_name = "Running late"
  text         = %q
  %s
}`, text, extra)
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if s.Object("message-templates", id) != "" || s.Len("message-templates") != 1 {
				return fmt.Errorf("template %s still exists after destroy, or the seeded template is gone", id)
			}
			return expect("delete calls", len(s.Find("DELETE", "/message-store-templates/"+id)), 1)
		},
		Steps: []resource.TestStep{
			{
				Config: config("Our technician is running about 15 minutes late.", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "scope", "Company"),
					resource.TestCheckResourceAttr(name, "site_id", "main-site"),
					func(st *terraform.State) (err error) {
						if id, err = stateID(st, name); err != nil {
							return err
						}
						return structureExpectSent(s, "POST", "/message-store-templates", map[string]string{
							"displayName": "Running late", "body.text": "Our technician is running about 15 minutes late.", "site": "<nil>",
						})
					},
				),
			},
			{
				Config: config("Our technician is running about 30 minutes late.", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "text", "Our technician is running about 30 minutes late."),
					check(func() error {
						return structureExpectSent(s, "PUT", "/message-store-templates/"+id, map[string]string{
							"displayName": "Running late", "body.text": "Our technician is running about 30 minutes late.", "site": "<nil>",
						})
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				Config: config("Our technician is running about 30 minutes late.", `site_id = "4001"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "site_id", "4001"),
					check(func() error {
						return structureExpectSent(s, "PUT", "/message-store-templates/"+id, map[string]string{"site.id": "4001"})
					}),
				),
			},
		},
	})
}

func TestCallRecordingSettingsResource(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	const name = "ringcentral_call_recording_settings.this"
	config := func(blocks string) string {
		return providerBlock(s) + fmt.Sprintf(`
resource "ringcentral_call_recording_settings" "this" {
%s
}`, blocks)
	}
	const onDemand = `
  on_demand = {
    enabled = false
  }`
	stored := func(want string) error {
		got, err := structureStoredRecording(s)
		if err != nil {
			return err
		}
		return expect("stored settings", got, want)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			if err := expect("delete calls", len(s.Find("DELETE", "/call-recording")), 0); err != nil {
				return err
			}
			return stored("onDemand=false automatic=true tones=true announcement=false mute=true")
		},
		Steps: []resource.TestStep{
			{
				Config:      config(""),
				ExpectError: regexp.MustCompile(`(?s)At least one attribute out of.*must be specified`),
			},
			{
				Config: config(onDemand + `
  automatic = {
    enabled             = true
    outbound_call_tones = true
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "account"),
					resource.TestCheckResourceAttr(name, "on_demand.retention_period", "90"),
					resource.TestCheckResourceAttr(name, "automatic.allow_mute", "false"),
					resource.TestCheckResourceAttr(name, "automatic.max_number_limit", "100000"),
					check(func() error {
						if err := structureExpectSent(s, "PUT", "/call-recording", map[string]string{
							"onDemand": "map[enabled:false]", "automatic": "map[enabled:true outboundCallTones:true]", "greetings": "<nil>",
						}); err != nil {
							return err
						}
						return stored("onDemand=false automatic=true tones=true announcement=false mute=false")
					}),
				),
			},
			{
				Config: config(onDemand + `
  automatic = {
    enabled             = true
    outbound_call_tones = true
    allow_mute          = true
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "automatic.allow_mute", "true"),
					check(func() error {
						return structureExpectSent(s, "PUT", "/call-recording", map[string]string{"automatic.allowMute": "true", "automatic.retentionPeriod": "<nil>"})
					}),
				),
			},
			{ResourceName: name, ImportState: true, ImportStateVerify: true},
			{
				ResourceName: name, ImportState: true, ImportStateId: "other",
				ExpectError: regexp.MustCompile(`imported with the id .account.`),
			},
			{
				Config: config(`
  automatic = {
    enabled = true
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "on_demand.enabled"),
					resource.TestCheckResourceAttr(name, "automatic.outbound_call_tones", "true"),
					check(func() error {
						return structureExpectSent(s, "PUT", "/call-recording", map[string]string{"onDemand": "<nil>", "automatic.enabled": "true"})
					}),
				),
			},
		},
	})
}

// structureStoredRecording summarises the call recording flags the mock holds.
func structureStoredRecording(s *rcmock.Server) (string, error) {
	var settings struct {
		OnDemand  struct{ Enabled bool }
		Automatic struct{ Enabled, OutboundCallTones, OutboundCallAnnouncement, AllowMute bool }
	}
	if err := json.Unmarshal([]byte(s.Object("call-recording", "account")), &settings); err != nil {
		return "", err
	}
	a := settings.Automatic
	return fmt.Sprintf("onDemand=%t automatic=%t tones=%t announcement=%t mute=%t", settings.OnDemand.Enabled, a.Enabled,
		a.OutboundCallTones, a.OutboundCallAnnouncement, a.AllowMute), nil
}

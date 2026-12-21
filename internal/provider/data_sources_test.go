package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const allDataSources = `
data "ringcentral_account" "this" {}
data "ringcentral_service_info" "this" {}
data "ringcentral_extensions" "all" {}
data "ringcentral_extensions" "active_users" {
  types    = ["User"]
  statuses = ["Enabled"]
}
data "ringcentral_phone_numbers" "all" {}
data "ringcentral_phone_numbers" "direct" {
  usage_types = ["DirectNumber"]
}
data "ringcentral_sites" "this" {}
data "ringcentral_call_queues" "this" {}
data "ringcentral_ivr_menus" "this" {}
data "ringcentral_user_roles" "all" {}
data "ringcentral_user_roles" "custom" {
  custom_only = true
}
`

func dataSourceChecks() resource.TestCheckFunc {
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "id", "400100200"),
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "main_number", "+15555550100"),
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "operator_extension_number", "101"),
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "service_plan_name", "RingEX Advanced"),
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "timezone", "US/Eastern"),
		resource.TestCheckResourceAttr("data.ringcentral_account.this", "max_extension_number_length", "6"),
		resource.TestCheckResourceAttr("data.ringcentral_service_info.this", "service_plan_edition", "Advanced"),
		resource.TestCheckResourceAttr("data.ringcentral_service_info.this", "included_phone_lines", "20"),
		resource.TestCheckResourceAttr("data.ringcentral_service_info.this", "features.SMS", "true"),
		resource.TestCheckResourceAttr("data.ringcentral_service_info.this", "features.HotDesking", "false"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.all", "extensions.#", "5"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.active_users", "extensions.#", "2"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.active_users", "extensions.0.id", "1001"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.active_users", "extensions.0.extension_number", "101"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.active_users", "extensions.0.email", "avery@example.com"),
		resource.TestCheckResourceAttr("data.ringcentral_extensions.active_users", "extensions.0.site_id", "main-site"),
		resource.TestCheckResourceAttr("data.ringcentral_phone_numbers.all", "phone_numbers.#", "3"),
		resource.TestCheckResourceAttr("data.ringcentral_phone_numbers.direct", "phone_numbers.#", "1"),
		resource.TestCheckResourceAttr("data.ringcentral_phone_numbers.direct", "phone_numbers.0.phone_number", "+15555550101"),
		resource.TestCheckResourceAttr("data.ringcentral_phone_numbers.direct", "phone_numbers.0.extension_id", "1001"),
		resource.TestCheckResourceAttr("data.ringcentral_sites.this", "sites.#", "2"),
		resource.TestCheckResourceAttr("data.ringcentral_sites.this", "sites.1.name", "Springfield Office"),
		resource.TestCheckResourceAttr("data.ringcentral_sites.this", "sites.1.city", "Springfield"),
		resource.TestCheckResourceAttr("data.ringcentral_call_queues.this", "call_queues.#", "1"),
		resource.TestCheckResourceAttr("data.ringcentral_call_queues.this", "call_queues.0.name", "Support Queue"),
		resource.TestCheckResourceAttr("data.ringcentral_ivr_menus.this", "ivr_menus.0.extension_number", "301"),
		resource.TestCheckResourceAttr("data.ringcentral_user_roles.all", "roles.#", "2"),
		resource.TestCheckResourceAttr("data.ringcentral_user_roles.custom", "roles.#", "1"),
		resource.TestCheckResourceAttr("data.ringcentral_user_roles.custom", "roles.0.display_name", "Front Desk"),
	)
}

func TestDataSources(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + allDataSources,
			Check: resource.ComposeAggregateTestCheckFunc(dataSourceChecks(), check(func() error {
				return expect("write calls", len(s.Writes()), 0)
			})),
		}},
	})
}

func TestDataSourcesFollowPages(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.SetPageSize(1)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(s) + allDataSources,
			Check:  dataSourceChecks(),
		}},
	})
}

func TestDataSourceForbiddenIsExplained(t *testing.T) {
	t.Parallel()
	s := newMock(t)
	s.Deny("GET", "/restapi/v1.0/account/~/user-role")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config:      providerBlock(s) + `data "ringcentral_user_roles" "all" {}`,
			ExpectError: regexp.MustCompile(`(?s)Unable to list RingCentral user roles.*HTTP 403: CMN-408.*"ReadUserRoles"`),
		}},
	})
}

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/smith-system/terraform-provider-ringcentral/internal/rcmock"
)

func factories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"ringcentral": providerserver.NewProtocol6WithError(New("test")()),
	}
}

func newMock(t *testing.T) *rcmock.Server {
	t.Helper()
	s := rcmock.New()
	t.Cleanup(s.Close)
	return s
}

func providerBlock(s *rcmock.Server) string {
	return fmt.Sprintf(`
provider "ringcentral" {
  client_id     = "test-client"
  client_secret = "test-secret"
  jwt           = "test-jwt"
  server_url    = %q
}
`, s.URL)
}

func check(f func() error) resource.TestCheckFunc {
	return func(*terraform.State) error { return f() }
}

func expect(what string, got, want any) error {
	if fmt.Sprint(got) != fmt.Sprint(want) {
		return fmt.Errorf("%s = %v, want %v", what, got, want)
	}
	return nil
}

func TestProviderMissingCredentials(t *testing.T) {
	for _, name := range []string{"RC_APP_CLIENT_ID", "RC_APP_CLIENT_SECRET", "RC_USER_JWT", "RC_SERVER_URL"} {
		t.Setenv(name, "")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config:      `data "ringcentral_account" "this" {}`,
			ExpectError: regexp.MustCompile(`Missing RingCentral client_id`),
		}},
	})
}

func TestProviderCredentialsFromEnvironment(t *testing.T) {
	s := newMock(t)
	t.Setenv("RC_APP_CLIENT_ID", "env-client")
	t.Setenv("RC_APP_CLIENT_SECRET", "env-secret")
	t.Setenv("RC_USER_JWT", "env-jwt")
	t.Setenv("RC_SERVER_URL", s.URL)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: `data "ringcentral_account" "this" {}`,
			Check:  resource.TestCheckResourceAttr("data.ringcentral_account.this", "main_number", "+15555550100"),
		}},
	})
}

func TestProviderRejectedCredentials(t *testing.T) {
	s := newMock(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "ringcentral" {
  client_id     = "test-client"
  client_secret = "test-secret"
  jwt           = "bad-jwt"
  server_url    = %q
}
data "ringcentral_account" "this" {}`, s.URL),
			ExpectError: regexp.MustCompile(`invalid_grant Invalid JWT`),
		}},
	})
}

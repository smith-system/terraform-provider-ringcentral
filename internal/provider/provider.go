// Package provider implements the RingCentral provider for Terraform and OpenTofu.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var _ provider.Provider = &ringCentralProvider{}

type ringCentralProvider struct {
	version string
}

type providerModel struct {
	ClientID     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
	JWT          types.String `tfsdk:"jwt"`
	ServerURL    types.String `tfsdk:"server_url"`
}

// New returns the provider factory for the given build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ringCentralProvider{version: version}
	}
}

func (p *ringCentralProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ringcentral"
	resp.Version = p.version
}

func (p *ringCentralProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a RingCentral RingEX phone system: call queues, IVR menus, business hours, " +
			"answering rules, custom user roles and extensions. The provider signs in with the JWT auth flow of a " +
			"private RingCentral REST API app.",
		Attributes: map[string]schema.Attribute{
			"client_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Client ID of the RingCentral app. Can also be set with `RC_APP_CLIENT_ID`.",
			},
			"client_secret": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Client secret of the RingCentral app. Can also be set with `RC_APP_CLIENT_SECRET`.",
			},
			"jwt": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "JWT credential of the RingCentral user the provider acts as. Can also be set with " +
					"`RC_USER_JWT`. What the provider may read and change is decided by this user's role.",
			},
			"server_url": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Base URL of the RingCentral API. Defaults to `" + client.DefaultServerURL +
					"`. Can also be set with `RC_SERVER_URL`.",
			},
		},
	}
}

func (p *ringCentralProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	settings := []struct {
		attr     string
		env      string
		value    types.String
		required bool
	}{
		{"client_id", "RC_APP_CLIENT_ID", cfg.ClientID, true},
		{"client_secret", "RC_APP_CLIENT_SECRET", cfg.ClientSecret, true},
		{"jwt", "RC_USER_JWT", cfg.JWT, true},
		{"server_url", "RC_SERVER_URL", cfg.ServerURL, false},
	}
	resolved := map[string]string{}
	for _, s := range settings {
		if s.value.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(s.attr), "Unknown RingCentral "+s.attr,
				"The value is not known yet. Set it to a known value or use the "+s.env+" environment variable.")
			continue
		}
		v := s.value.ValueString()
		if v == "" {
			v = os.Getenv(s.env)
		}
		if v == "" && s.required {
			resp.Diagnostics.AddAttributeError(path.Root(s.attr), "Missing RingCentral "+s.attr,
				"Set "+s.attr+" in the provider block or the "+s.env+" environment variable.")
		}
		resolved[s.attr] = v
	}
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := client.New(client.Config{
		ServerURL:    resolved["server_url"],
		ClientID:     resolved["client_id"],
		ClientSecret: resolved["client_secret"],
		JWT:          resolved["jwt"],
		UserAgent:    "terraform-provider-ringcentral/" + p.version,
	})
	if err != nil {
		resp.Diagnostics.AddError("Invalid RingCentral provider configuration", err.Error())
		return
	}
	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *ringCentralProvider) Resources(_ context.Context) []func() resource.Resource {
	return append([]func() resource.Resource{
		newCallQueueResource,
		newIVRMenuResource,
		newBusinessHoursResource,
		newCompanyAnsweringRuleResource,
		newAnsweringRuleResource,
		newUserRoleResource,
		newExtensionResource,
	}, extraResources...)
}

func (p *ringCentralProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return append([]func() datasource.DataSource{
		newAccountDataSource,
		newServiceInfoDataSource,
		newExtensionsDataSource,
		newPhoneNumbersDataSource,
		newSitesDataSource,
		newCallQueuesDataSource,
		newIVRMenusDataSource,
		newUserRolesDataSource,
	}, extraDataSources...)
}

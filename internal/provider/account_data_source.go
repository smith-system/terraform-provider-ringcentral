package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

type accountDataSource struct{ dataSourceBase }

func newAccountDataSource() datasource.DataSource { return &accountDataSource{} }

type accountModel struct {
	ID                       types.String `tfsdk:"id"`
	MainNumber               types.String `tfsdk:"main_number"`
	Status                   types.String `tfsdk:"status"`
	SetupWizardState         types.String `tfsdk:"setup_wizard_state"`
	OperatorExtensionID      types.String `tfsdk:"operator_extension_id"`
	OperatorExtensionNumber  types.String `tfsdk:"operator_extension_number"`
	ServicePlanName          types.String `tfsdk:"service_plan_name"`
	BrandName                types.String `tfsdk:"brand_name"`
	HomeCountry              types.String `tfsdk:"home_country"`
	Timezone                 types.String `tfsdk:"timezone"`
	Language                 types.String `tfsdk:"language"`
	MaxExtensionNumberLength types.Int64  `tfsdk:"max_extension_number_length"`
}

func (d *accountDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_account"
}

func (d *accountDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the RingCentral account the credentials belong to.",
		Attributes: map[string]schema.Attribute{
			"id":                        computed("Internal identifier of the account."),
			"main_number":               computed("Main company number in E.164 format."),
			"status":                    computed("Account status, for example `Confirmed`."),
			"setup_wizard_state":        computed("State of the initial setup wizard."),
			"operator_extension_id":     computed("Identifier of the operator extension."),
			"operator_extension_number": computed("Extension number of the operator extension."),
			"service_plan_name":         computed("Name of the service plan."),
			"brand_name":                computed("Name of the RingCentral brand the account is on."),
			"home_country":              computed("Name of the home country."),
			"timezone":                  computed("Name of the account timezone."),
			"language":                  computed("Locale code of the account language."),
			"max_extension_number_length": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Longest extension number the account allows.",
			},
		},
	}
}

func (d *accountDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var acct client.AccountInfo
	if err := d.client.Get(ctx, client.Account, client.GroupLight, &acct); err != nil {
		addAPIError(&resp.Diagnostics, "read the RingCentral account", err, access{"ReadAccounts", "ReadCompanyInfo"})
		return
	}
	m := accountModel{
		ID:                       idOrNull(acct.ID),
		MainNumber:               strOrNull(acct.MainNumber),
		Status:                   strOrNull(acct.Status),
		SetupWizardState:         strOrNull(acct.SetupWizardState),
		OperatorExtensionID:      types.StringNull(),
		OperatorExtensionNumber:  types.StringNull(),
		ServicePlanName:          types.StringNull(),
		BrandName:                types.StringNull(),
		HomeCountry:              types.StringNull(),
		Timezone:                 types.StringNull(),
		Language:                 types.StringNull(),
		MaxExtensionNumberLength: types.Int64Null(),
	}
	if acct.Operator != nil {
		m.OperatorExtensionID = idOrNull(acct.Operator.ID)
		m.OperatorExtensionNumber = strOrNull(acct.Operator.ExtensionNumber)
	}
	if si := acct.ServiceInfo; si != nil {
		if si.ServicePlan != nil {
			m.ServicePlanName = strOrNull(si.ServicePlan.Name)
		}
		if si.Brand != nil {
			m.BrandName = strOrNull(si.Brand.Name)
		}
	}
	if rs := acct.RegionalSettings; rs != nil {
		if rs.HomeCountry != nil {
			m.HomeCountry = strOrNull(rs.HomeCountry.Name)
		}
		if rs.Timezone != nil {
			m.Timezone = strOrNull(rs.Timezone.Name)
		}
		if rs.Language != nil {
			m.Language = strOrNull(rs.Language.LocaleCode)
		}
	}
	if acct.Limits != nil {
		m.MaxExtensionNumberLength = intOrNull(acct.Limits.MaxExtensionNumberLength)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

type serviceInfoDataSource struct{ dataSourceBase }

func newServiceInfoDataSource() datasource.DataSource { return &serviceInfoDataSource{} }

type serviceInfoModel struct {
	ServicePlanID       types.String `tfsdk:"service_plan_id"`
	ServicePlanName     types.String `tfsdk:"service_plan_name"`
	ServicePlanEdition  types.String `tfsdk:"service_plan_edition"`
	BillingPlanName     types.String `tfsdk:"billing_plan_name"`
	BillingPlanType     types.String `tfsdk:"billing_plan_type"`
	IncludedPhoneLines  types.Int64  `tfsdk:"included_phone_lines"`
	BrandID             types.String `tfsdk:"brand_id"`
	BrandName           types.String `tfsdk:"brand_name"`
	MeetingSize         types.Int64  `tfsdk:"meeting_size"`
	MaxMonitoredPerUser types.Int64  `tfsdk:"max_monitored_extensions_per_user"`
	Features            types.Map    `tfsdk:"features"`
}

func (d *serviceInfoDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_info"
}

func (d *serviceInfoDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	num := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the service plan, billing plan, limits and feature flags of the account.",
		Attributes: map[string]schema.Attribute{
			"service_plan_id":                   str("Identifier of the service plan."),
			"service_plan_name":                 str("Name of the service plan."),
			"service_plan_edition":              str("Edition of the service plan."),
			"billing_plan_name":                 str("Name of the billing plan."),
			"billing_plan_type":                 str("Type of the billing plan."),
			"included_phone_lines":              num("Phone lines included in the billing plan."),
			"brand_id":                          str("Identifier of the RingCentral brand."),
			"brand_name":                        str("Name of the RingCentral brand."),
			"meeting_size":                      num("Largest meeting the plan allows."),
			"max_monitored_extensions_per_user": num("How many extensions one user may monitor."),
			"features": schema.MapAttribute{
				Computed:            true,
				ElementType:         types.BoolType,
				MarkdownDescription: "Service features by name, `true` when the feature is enabled for the account.",
			},
		},
	}
}

func (d *serviceInfoDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var si client.ServiceInfo
	if err := d.client.Get(ctx, client.Account+"/service-info", client.GroupLight, &si); err != nil {
		addAPIError(&resp.Diagnostics, "read the RingCentral service info", err, access{"ReadAccounts", "ReadServicePlanInfo"})
		return
	}
	m := serviceInfoModel{
		ServicePlanID:       types.StringNull(),
		ServicePlanName:     strOrNull(si.ServicePlanName),
		ServicePlanEdition:  types.StringNull(),
		BillingPlanName:     types.StringNull(),
		BillingPlanType:     types.StringNull(),
		IncludedPhoneLines:  types.Int64Null(),
		BrandID:             types.StringNull(),
		BrandName:           types.StringNull(),
		MeetingSize:         types.Int64Null(),
		MaxMonitoredPerUser: types.Int64Null(),
	}
	if p := si.ServicePlan; p != nil {
		m.ServicePlanID = idOrNull(p.ID)
		m.ServicePlanName = keepStr(p.Name, m.ServicePlanName)
		m.ServicePlanEdition = strOrNull(p.Edition)
	}
	if p := si.BillingPlan; p != nil {
		m.BillingPlanName = strOrNull(p.Name)
		m.BillingPlanType = strOrNull(p.Type)
		m.IncludedPhoneLines = intOrNull(p.IncludedPhoneLines)
	}
	if si.Brand != nil {
		m.BrandID = idOrNull(si.Brand.ID)
		m.BrandName = strOrNull(si.Brand.Name)
	}
	if si.Limits != nil {
		m.MeetingSize = intOrNull(si.Limits.MeetingSize)
		m.MaxMonitoredPerUser = intOrNull(si.Limits.MaxMonitoredExtensionsPerUser)
	}
	features := map[string]attr.Value{}
	for _, f := range si.ServiceFeatures {
		features[f.FeatureName] = types.BoolValue(f.Enabled)
	}
	m.Features = types.MapValueMust(types.BoolType, features)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

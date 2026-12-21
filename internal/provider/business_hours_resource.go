package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

const companyID = "company"

var (
	_ resource.ResourceWithConfigure   = &businessHoursResource{}
	_ resource.ResourceWithImportState = &businessHoursResource{}
)

type businessHoursResource struct{ resourceBase }

func newBusinessHoursResource() resource.Resource { return &businessHoursResource{} }

type businessHoursModel struct {
	ID           types.String       `tfsdk:"id"`
	ExtensionID  types.String       `tfsdk:"extension_id"`
	WeeklyRanges *weeklyRangesModel `tfsdk:"weekly_ranges"`
}

func (r *businessHoursResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_business_hours"
}

func (r *businessHoursResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the business hours of the company or of one extension (a user, call queue or site).\n\n" +
			"Business hours always exist in RingCentral, so creating this resource overwrites the current schedule and " +
			"destroying it only removes it from state and leaves the schedule as it is.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`company` for the company hours, otherwise the extension id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"extension_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Identifier of the extension whose hours are managed. Leave out to manage the company hours.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"weekly_ranges": weeklyRangesAttribute("Opening hours per weekday. Days that are left out are closed. " +
				"Leave the whole block out for 24 hours a day, 7 days a week."),
		},
	}
}

func (r *businessHoursResource) path(m *businessHoursModel) string {
	if known(m.ExtensionID) {
		return client.Account + "/extension/" + m.ExtensionID.ValueString() + "/business-hours"
	}
	return client.Account + "/business-hours"
}

func (r *businessHoursResource) write(ctx context.Context, m *businessHoursModel) error {
	body := client.BusinessHours{Schedule: &client.Schedule{WeeklyRanges: weeklyToAPI(m.WeeklyRanges)}}
	var out client.BusinessHours
	if err := r.client.Put(ctx, r.path(m), client.GroupMedium, body, &out); err != nil {
		return err
	}
	r.fill(m, &out)
	return nil
}

func (r *businessHoursResource) fill(m *businessHoursModel, api *client.BusinessHours) {
	m.ID = types.StringValue(companyID)
	if known(m.ExtensionID) {
		m.ID = m.ExtensionID
	}
	var weekly *client.WeeklyRanges
	if api.Schedule != nil {
		weekly = api.Schedule.WeeklyRanges
	}
	m.WeeklyRanges = weeklyFromAPI(weekly, m.WeeklyRanges)
}

var businessHoursWrite = access{"EditExtensions", "EditUserAnsweringRules"}

func (r *businessHoursResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m businessHoursModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "set RingCentral business hours", err, businessHoursWrite)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *businessHoursResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m businessHoursModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.BusinessHours
	if err := r.client.Get(ctx, r.path(&m), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read RingCentral business hours", err, access{"ReadAccounts", "ReadCompanyAnsweringRules or ReadExtensions"})
		return
	}
	r.fill(&m, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *businessHoursResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m businessHoursModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "update RingCentral business hours", err, businessHoursWrite)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *businessHoursResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Business hours left in place",
		"Business hours cannot be deleted in RingCentral. The resource was removed from state and the schedule was left as it is.")
}

func (r *businessHoursResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	if req.ID != companyID {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("extension_id"), req.ID)...)
	}
}

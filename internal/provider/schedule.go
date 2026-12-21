package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

type timeRangeModel struct {
	From types.String `tfsdk:"from"`
	To   types.String `tfsdk:"to"`
}

type weeklyRangesModel struct {
	Monday    []timeRangeModel `tfsdk:"monday"`
	Tuesday   []timeRangeModel `tfsdk:"tuesday"`
	Wednesday []timeRangeModel `tfsdk:"wednesday"`
	Thursday  []timeRangeModel `tfsdk:"thursday"`
	Friday    []timeRangeModel `tfsdk:"friday"`
	Saturday  []timeRangeModel `tfsdk:"saturday"`
	Sunday    []timeRangeModel `tfsdk:"sunday"`
}

type scheduleModel struct {
	WeeklyRanges *weeklyRangesModel `tfsdk:"weekly_ranges"`
	Ranges       []timeRangeModel   `tfsdk:"ranges"`
	Ref          types.String       `tfsdk:"ref"`
}

func timeRangeList(desc, fromDesc, toDesc string) schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: desc,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"from": schema.StringAttribute{Required: true, MarkdownDescription: fromDesc},
				"to":   schema.StringAttribute{Required: true, MarkdownDescription: toDesc},
			},
		},
	}
}

func weeklyRangesAttribute(desc string) schema.SingleNestedAttribute {
	day := func(name string) schema.ListNestedAttribute {
		return timeRangeList("Time intervals on "+name+".", "Start time as `hh:mm`.", "End time as `hh:mm`.")
	}
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: desc,
		Attributes: map[string]schema.Attribute{
			"monday":    day("Monday"),
			"tuesday":   day("Tuesday"),
			"wednesday": day("Wednesday"),
			"thursday":  day("Thursday"),
			"friday":    day("Friday"),
			"saturday":  day("Saturday"),
			"sunday":    day("Sunday"),
		},
	}
}

func scheduleAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "When the rule applies. Set exactly one of `weekly_ranges`, `ranges` or `ref`. " +
			"Leave the whole block out for a rule that is not limited by time.",
		Attributes: map[string]schema.Attribute{
			"weekly_ranges": weeklyRangesAttribute("Weekly schedule."),
			"ranges": timeRangeList("Specific date ranges, for example a holiday.",
				"Start of the range as an ISO 8601 timestamp.", "End of the range as an ISO 8601 timestamp."),
			"ref": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Use the business hours schedule: `BusinessHours` or `AfterHours`.",
			},
		},
	}
}

func intervalsToAPI(in []timeRangeModel) []client.TimeInterval {
	out := make([]client.TimeInterval, 0, len(in))
	for _, r := range in {
		out = append(out, client.TimeInterval{From: r.From.ValueString(), To: r.To.ValueString()})
	}
	return out
}

// intervalsFromAPI keeps an empty configured list empty instead of turning it into null.
func intervalsFromAPI(api []client.TimeInterval, prior []timeRangeModel) []timeRangeModel {
	if len(api) == 0 {
		if prior != nil {
			return []timeRangeModel{}
		}
		return nil
	}
	out := make([]timeRangeModel, 0, len(api))
	for _, r := range api {
		out = append(out, timeRangeModel{From: types.StringValue(r.From), To: types.StringValue(r.To)})
	}
	return out
}

func weeklyToAPI(m *weeklyRangesModel) *client.WeeklyRanges {
	if m == nil {
		return nil
	}
	return &client.WeeklyRanges{
		Monday:    intervalsToAPI(m.Monday),
		Tuesday:   intervalsToAPI(m.Tuesday),
		Wednesday: intervalsToAPI(m.Wednesday),
		Thursday:  intervalsToAPI(m.Thursday),
		Friday:    intervalsToAPI(m.Friday),
		Saturday:  intervalsToAPI(m.Saturday),
		Sunday:    intervalsToAPI(m.Sunday),
	}
}

func weeklyEmpty(w *client.WeeklyRanges) bool {
	return w == nil || len(w.Monday)+len(w.Tuesday)+len(w.Wednesday)+len(w.Thursday)+len(w.Friday)+len(w.Saturday)+len(w.Sunday) == 0
}

func weeklyFromAPI(api *client.WeeklyRanges, prior *weeklyRangesModel) *weeklyRangesModel {
	if prior == nil {
		if weeklyEmpty(api) {
			return nil
		}
		prior = &weeklyRangesModel{}
	}
	if api == nil {
		api = &client.WeeklyRanges{}
	}
	return &weeklyRangesModel{
		Monday:    intervalsFromAPI(api.Monday, prior.Monday),
		Tuesday:   intervalsFromAPI(api.Tuesday, prior.Tuesday),
		Wednesday: intervalsFromAPI(api.Wednesday, prior.Wednesday),
		Thursday:  intervalsFromAPI(api.Thursday, prior.Thursday),
		Friday:    intervalsFromAPI(api.Friday, prior.Friday),
		Saturday:  intervalsFromAPI(api.Saturday, prior.Saturday),
		Sunday:    intervalsFromAPI(api.Sunday, prior.Sunday),
	}
}

func scheduleToAPI(m *scheduleModel) *client.Schedule {
	if m == nil {
		return nil
	}
	s := &client.Schedule{WeeklyRanges: weeklyToAPI(m.WeeklyRanges), Ref: m.Ref.ValueString()}
	if len(m.Ranges) > 0 {
		s.Ranges = intervalsToAPI(m.Ranges)
	}
	return s
}

func scheduleFromAPI(api *client.Schedule, prior *scheduleModel) *scheduleModel {
	if api == nil {
		api = &client.Schedule{}
	}
	if prior == nil {
		if weeklyEmpty(api.WeeklyRanges) && len(api.Ranges) == 0 && api.Ref == "" {
			return nil
		}
		prior = &scheduleModel{}
	}
	return &scheduleModel{
		WeeklyRanges: weeklyFromAPI(api.WeeklyRanges, prior.WeeklyRanges),
		Ranges:       intervalsFromAPI(api.Ranges, prior.Ranges),
		Ref:          strOrNull(api.Ref),
	}
}

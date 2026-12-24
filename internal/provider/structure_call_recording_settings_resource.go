package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &callRecordingSettingsResource{}
	_ resource.ResourceWithImportState = &callRecordingSettingsResource{}
)

type callRecordingSettingsResource struct{ resourceBase }

func newCallRecordingSettingsResource() resource.Resource { return &callRecordingSettingsResource{} }

type recordingOnDemandModel struct {
	Enabled         types.Bool  `tfsdk:"enabled"`
	RetentionPeriod types.Int64 `tfsdk:"retention_period"`
}

type recordingAutomaticModel struct {
	Enabled                  types.Bool  `tfsdk:"enabled"`
	OutboundCallTones        types.Bool  `tfsdk:"outbound_call_tones"`
	OutboundCallAnnouncement types.Bool  `tfsdk:"outbound_call_announcement"`
	AllowMute                types.Bool  `tfsdk:"allow_mute"`
	RetentionPeriod          types.Int64 `tfsdk:"retention_period"`
	MaxNumberLimit           types.Int64 `tfsdk:"max_number_limit"`
}

type callRecordingSettingsModel struct {
	ID        types.String             `tfsdk:"id"`
	OnDemand  *recordingOnDemandModel  `tfsdk:"on_demand"`
	Automatic *recordingAutomaticModel `tfsdk:"automatic"`
}

func (r *callRecordingSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_call_recording_settings"
}

func (r *callRecordingSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	flag := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional: true, Computed: true, MarkdownDescription: description,
			PlanModifiers: []planmodifier.Bool{keepBlockState()},
		}
	}
	reported := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Computed: true, MarkdownDescription: description,
			PlanModifiers: []planmodifier.Int64{keepBlockState()},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the call recording settings of the account: on demand and automatic recording.\n\n" +
			"The settings always exist, one set per account. Creating this resource adopts them and applies the " +
			"configured values; destroying it only removes them from the state and leaves the settings as they are. " +
			"Which extensions are recorded automatically, the recording greetings and the retention periods are not " +
			"managed here.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Always `account`.",
				PlanModifiers:       structureUseState(),
			},
			"on_demand": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "On demand recording, which a user starts during a call. Left alone when the block is not set.",
				Validators:          []validator.Object{objectvalidator.AtLeastOneOf(path.MatchRoot("automatic"))},
				Attributes: map[string]schema.Attribute{
					"enabled":          flag("Whether users may record calls on demand."),
					"retention_period": reported("Days an on demand recording is kept, as reported by RingCentral."),
				},
			},
			"automatic": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Automatic recording of the calls of chosen extensions. Left alone when the block is not set.",
				Attributes: map[string]schema.Attribute{
					"enabled": flag("Whether automatic call recording is on."),
					"outbound_call_tones": flag("The `outboundCallTones` setting of the API, which controls the periodic " +
						"tones or the recording announcement on outbound calls. The API documentation describes the two " +
						"outbound settings the other way round, so check the result in the admin portal."),
					"outbound_call_announcement": flag("The `outboundCallAnnouncement` setting of the API. See `outbound_call_tones`."),
					"allow_mute":                 flag("Whether users may mute automatic call recording."),
					"retention_period":           reported("Days an automatic recording is kept, as reported by RingCentral."),
					"max_number_limit":           reported("Largest number of automatic recordings the account may keep, as reported by RingCentral."),
				},
			},
		},
	}
}

var (
	recordingWrite = access{"EditAccounts", "EditCompanyInfo"}
	recordingRead  = access{"ReadAccounts", "ReadCompanyInfo"}
)

const (
	recordingPath = client.Account + "/call-recording"
	recordingID   = "account"
)

func (m *callRecordingSettingsModel) body() client.CallRecordingSettings {
	var body client.CallRecordingSettings
	if o := m.OnDemand; o != nil {
		body.OnDemand = &client.OnDemandRecording{Enabled: boolPtr(o.Enabled)}
	}
	if a := m.Automatic; a != nil {
		body.Automatic = &client.AutomaticRecording{
			Enabled:                  boolPtr(a.Enabled),
			OutboundCallTones:        boolPtr(a.OutboundCallTones),
			OutboundCallAnnouncement: boolPtr(a.OutboundCallAnnouncement),
			AllowMute:                boolPtr(a.AllowMute),
		}
	}
	return body
}

func (m *callRecordingSettingsModel) fromAPI(api *client.CallRecordingSettings, importing bool) {
	m.ID = types.StringValue(recordingID)
	if importing {
		m.OnDemand, m.Automatic = &recordingOnDemandModel{}, &recordingAutomaticModel{}
	}
	if o := m.OnDemand; o != nil {
		src := api.OnDemand
		if src == nil {
			src = &client.OnDemandRecording{}
		}
		o.Enabled = keepBool(src.Enabled, o.Enabled)
		o.RetentionPeriod = keepInt(src.RetentionPeriod, o.RetentionPeriod)
	}
	if a := m.Automatic; a != nil {
		src := api.Automatic
		if src == nil {
			src = &client.AutomaticRecording{}
		}
		a.Enabled = keepBool(src.Enabled, a.Enabled)
		a.OutboundCallTones = keepBool(src.OutboundCallTones, a.OutboundCallTones)
		a.OutboundCallAnnouncement = keepBool(src.OutboundCallAnnouncement, a.OutboundCallAnnouncement)
		a.AllowMute = keepBool(src.AllowMute, a.AllowMute)
		a.RetentionPeriod = keepInt(src.RetentionPeriod, a.RetentionPeriod)
		a.MaxNumberLimit = keepInt(src.MaxNumberLimit, a.MaxNumberLimit)
	}
}

func (r *callRecordingSettingsResource) write(ctx context.Context, m *callRecordingSettingsModel) error {
	var out client.CallRecordingSettings
	if err := r.client.Put(ctx, recordingPath, client.GroupMedium, m.body(), &out); err != nil {
		return err
	}
	m.fromAPI(&out, false)
	return nil
}

func (r *callRecordingSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m callRecordingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "set the RingCentral call recording settings", err, recordingWrite)
		return
	}
	var planned callRecordingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planned)...)
	keepPlanned(&planned, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callRecordingSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m callRecordingSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.CallRecordingSettings
	if err := r.client.Get(ctx, recordingPath, client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral call recording settings", err, recordingRead)
		return
	}
	m.fromAPI(&out, m.OnDemand == nil && m.Automatic == nil)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callRecordingSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m callRecordingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral call recording settings", err, recordingWrite)
		return
	}
	var planned callRecordingSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planned)...)
	keepPlanned(&planned, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callRecordingSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Call recording settings left in place",
		"Call recording settings cannot be deleted in RingCentral. The resource was removed from state and the settings were left as they are.")
}

func (r *callRecordingSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != recordingID {
		resp.Diagnostics.AddError("Unexpected import id", "The call recording settings are imported with the id `account`.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

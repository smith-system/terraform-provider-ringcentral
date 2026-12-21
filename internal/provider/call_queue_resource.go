package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &callQueueResource{}
	_ resource.ResourceWithImportState = &callQueueResource{}
)

type callQueueResource struct{ resourceBase }

func newCallQueueResource() resource.Resource { return &callQueueResource{} }

type serviceLevelModel struct {
	SLAGoal                   types.Int64 `tfsdk:"sla_goal"`
	SLAThresholdSeconds       types.Int64 `tfsdk:"sla_threshold_seconds"`
	IncludeAbandonedCalls     types.Bool  `tfsdk:"include_abandoned_calls"`
	AbandonedThresholdSeconds types.Int64 `tfsdk:"abandoned_threshold_seconds"`
}

type callQueueModel struct {
	ID                   types.String       `tfsdk:"id"`
	Name                 types.String       `tfsdk:"name"`
	ExtensionNumber      types.String       `tfsdk:"extension_number"`
	Email                types.String       `tfsdk:"email"`
	SiteID               types.String       `tfsdk:"site_id"`
	Status               types.String       `tfsdk:"status"`
	EditableMemberStatus types.Bool         `tfsdk:"editable_member_status"`
	AlertTimer           types.Int64        `tfsdk:"alert_timer"`
	ServiceLevelSettings *serviceLevelModel `tfsdk:"service_level_settings"`
	MemberExtensionIDs   types.Set          `tfsdk:"member_extension_ids"`
}

func (r *callQueueResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_call_queue"
}

func (r *callQueueResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a call queue: its name, extension number, settings and members.\n\n" +
			"A call queue is an extension of type `Department`. It is created and deleted through the extension API, " +
			"so destroying this resource deletes the queue together with its voicemail and greetings. Direct numbers " +
			"of the queue are kept as company numbers. Routing inside the queue (ring order, hold time, overflow) is " +
			"part of the queue's answering rules and is not managed by this resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the call queue, which is also its extension id.",
				PlanModifiers:       useState,
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the call queue.",
			},
			"extension_number": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Extension number of the queue. RingCentral picks one when left out.",
				PlanModifiers:       useState,
			},
			"email": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Contact email of the queue. RingCentral asks for one when a queue is created.",
				PlanModifiers:       useState,
			},
			"site_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Identifier of the site the queue belongs to, on multi-site accounts.",
				PlanModifiers:       useState,
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Status of the queue: `Enabled`, `Disabled` or `NotActivated`.",
				PlanModifiers:       useState,
			},
			"editable_member_status": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether members may change their own queue status.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"alert_timer": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Seconds a call waits before members are alerted. One of 5, 10, 15, 20, 30, 45, 60, " +
					"120, 180, 240, 300, 360, 420, 480, 540 or 600.",
				Validators: []validator.Int64{
					int64validator.OneOf(5, 10, 15, 20, 30, 45, 60, 120, 180, 240, 300, 360, 420, 480, 540, 600),
				},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"service_level_settings": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Service level targets of the queue. Left alone when the block is not set.",
				Attributes: map[string]schema.Attribute{
					"sla_goal": schema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "Target percentage of calls answered within the threshold.",
					},
					"sla_threshold_seconds": schema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "Seconds within which a call counts as answered in time.",
					},
					"include_abandoned_calls": schema.BoolAttribute{
						Optional:            true,
						MarkdownDescription: "Whether abandoned calls count in the service level.",
					},
					"abandoned_threshold_seconds": schema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "Abandoned calls shorter than this many seconds are not counted.",
					},
				},
			},
			"member_extension_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Extension ids of the queue members. Members are left alone when the attribute is not " +
					"set. Set it to `[]` to remove all members.",
			},
		},
	}
}

var (
	queueCreate   = access{"EditAccounts", "AddRemoveUsers"}
	queueSettings = access{"EditExtensions", "EditUserInfo"}
	queueMembers  = access{"EditExtensions", "Groups"}
	queueRead     = access{"ReadAccounts", "ReadExtensions"}
)

func queuePath(id string) string { return client.Account + "/call-queues/" + id }

func (m *callQueueModel) settingsBody(includeIdentity bool) (client.CallQueue, bool) {
	body := client.CallQueue{
		EditableMemberStatus: boolPtr(m.EditableMemberStatus),
		AlertTimer:           intPtr(m.AlertTimer),
	}
	if s := m.ServiceLevelSettings; s != nil {
		body.ServiceLevelSettings = &client.ServiceLevelSettings{
			SLAGoal:                   intPtr(s.SLAGoal),
			SLAThresholdSeconds:       intPtr(s.SLAThresholdSeconds),
			IncludeAbandonedCalls:     boolPtr(s.IncludeAbandonedCalls),
			AbandonedThresholdSeconds: intPtr(s.AbandonedThresholdSeconds),
		}
	}
	needed := body.EditableMemberStatus != nil || body.AlertTimer != nil || body.ServiceLevelSettings != nil
	if includeIdentity {
		body.Name = m.Name.ValueString()
		if known(m.ExtensionNumber) {
			body.ExtensionNumber = m.ExtensionNumber.ValueString()
		}
		needed = true
	}
	return body, needed
}

// settle turns computed values the API did not report into null.
func (m *callQueueModel) settle() {
	m.ExtensionNumber = keepStr("", m.ExtensionNumber)
	m.Email = keepStr("", m.Email)
	m.SiteID = keepStr("", m.SiteID)
	m.Status = keepStr("", m.Status)
	m.EditableMemberStatus = keepBool(nil, m.EditableMemberStatus)
	m.AlertTimer = keepInt(nil, m.AlertTimer)
}

func (r *callQueueResource) syncMembers(ctx context.Context, id string, want types.Set, diags *diag.Diagnostics) {
	if !known(want) {
		return
	}
	current, err := r.memberIDs(ctx, id)
	if err != nil {
		addAPIError(diags, "list the members of the RingCentral call queue", err, queueRead)
		return
	}
	wanted := setStrings(ctx, want, diags)
	body := client.BulkAssign{
		AddedExtensionIDs:   difference(wanted, current),
		RemovedExtensionIDs: difference(current, wanted),
	}
	if len(body.AddedExtensionIDs)+len(body.RemovedExtensionIDs) == 0 {
		return
	}
	if err := r.client.Post(ctx, queuePath(id)+"/bulk-assign", client.GroupHeavy, body, nil); err != nil {
		addAPIError(diags, "change the members of the RingCentral call queue", err, queueMembers)
	}
}

func (r *callQueueResource) memberIDs(ctx context.Context, id string) ([]string, error) {
	members, err := client.List[client.CallQueueMember](ctx, r.client, queuePath(id)+"/members", client.GroupLight, 1000)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, string(m.ID))
	}
	return ids, nil
}

// refresh reads the queue back; found is false when it no longer exists.
func (r *callQueueResource) refresh(ctx context.Context, m *callQueueModel, withMembers bool, diags *diag.Diagnostics) (found bool) {
	id := m.ID.ValueString()
	var q client.CallQueue
	if err := r.client.Get(ctx, queuePath(id), client.GroupLight, &q); err != nil {
		if client.IsNotFound(err) {
			return false
		}
		addAPIError(diags, "read the RingCentral call queue", err, queueRead)
		return true
	}
	m.Name = keepStr(q.Name, m.Name)
	m.ExtensionNumber = keepStr(q.ExtensionNumber, m.ExtensionNumber)
	m.Status = keepStr(q.Status, m.Status)
	m.EditableMemberStatus = keepBool(q.EditableMemberStatus, m.EditableMemberStatus)
	m.AlertTimer = keepInt(q.AlertTimer, m.AlertTimer)
	if s, api := m.ServiceLevelSettings, q.ServiceLevelSettings; s != nil && api != nil {
		if known(s.SLAGoal) {
			s.SLAGoal = keepInt(api.SLAGoal, s.SLAGoal)
		}
		if known(s.SLAThresholdSeconds) {
			s.SLAThresholdSeconds = keepInt(api.SLAThresholdSeconds, s.SLAThresholdSeconds)
		}
		if known(s.IncludeAbandonedCalls) {
			s.IncludeAbandonedCalls = keepBool(api.IncludeAbandonedCalls, s.IncludeAbandonedCalls)
		}
		if known(s.AbandonedThresholdSeconds) {
			s.AbandonedThresholdSeconds = keepInt(api.AbandonedThresholdSeconds, s.AbandonedThresholdSeconds)
		}
	}

	var ext client.Extension
	err := r.client.Get(ctx, client.Account+"/extension/"+id, client.GroupLight, &ext)
	switch {
	case err == nil:
		if ext.Contact != nil {
			m.Email = keepStr(ext.Contact.Email, m.Email)
		}
		if ext.Site != nil {
			m.SiteID = keepStr(string(ext.Site.ID), m.SiteID)
		}
	case !client.IsForbidden(err) && !client.IsNotFound(err):
		addAPIError(diags, "read the extension of the RingCentral call queue", err, queueRead)
	}
	m.settle()

	if withMembers {
		ids, err := r.memberIDs(ctx, id)
		if err != nil {
			addAPIError(diags, "list the members of the RingCentral call queue", err, queueRead)
			return true
		}
		m.MemberExtensionIDs = stringSet(ids)
	}
	return true
}

func (r *callQueueResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m callQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	create := client.Extension{
		Type:    "Department",
		Contact: &client.Contact{FirstName: m.Name.ValueString()},
	}
	if known(m.ExtensionNumber) {
		create.ExtensionNumber = m.ExtensionNumber.ValueString()
	}
	if known(m.Email) {
		create.Contact.Email = m.Email.ValueString()
	}
	if known(m.SiteID) {
		create.Site = &client.Named{ID: client.ID(m.SiteID.ValueString())}
	}
	var created client.Extension
	if err := r.client.Post(ctx, client.Account+"/extension", client.GroupMedium, create, &created); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral call queue", err, queueCreate)
		return
	}
	m.ID = types.StringValue(string(created.ID))
	m.ExtensionNumber = keepStr(created.ExtensionNumber, m.ExtensionNumber)
	m.Status = keepStr(created.Status, m.Status)

	if body, needed := m.settingsBody(false); needed {
		if err := r.client.Put(ctx, queuePath(m.ID.ValueString()), client.GroupLight, body, nil); err != nil {
			addAPIError(&resp.Diagnostics, "apply the settings of the new RingCentral call queue", err, queueSettings)
		}
	}
	r.syncMembers(ctx, m.ID.ValueString(), m.MemberExtensionIDs, &resp.Diagnostics)
	r.refresh(ctx, &m, known(m.MemberExtensionIDs), &resp.Diagnostics)
	m.settle()
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m callQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importing := m.Name.IsNull()
	if !r.refresh(ctx, &m, importing || known(m.MemberExtensionIDs), &resp.Diagnostics) {
		resp.State.RemoveResource(ctx)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state callQueueModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	m.ID = state.ID

	body, _ := m.settingsBody(true)
	if err := r.client.Put(ctx, queuePath(id), client.GroupLight, body, nil); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral call queue", err, queueSettings)
		return
	}
	ext := client.Extension{}
	if known(m.Email) && !m.Email.Equal(state.Email) {
		ext.Contact = &client.Contact{Email: m.Email.ValueString()}
	}
	if known(m.SiteID) && !m.SiteID.Equal(state.SiteID) {
		ext.Site = &client.Named{ID: client.ID(m.SiteID.ValueString())}
	}
	if ext.Contact != nil || ext.Site != nil {
		if err := r.client.Put(ctx, client.Account+"/extension/"+id, client.GroupMedium, ext, nil); err != nil {
			addAPIError(&resp.Diagnostics, "update the extension of the RingCentral call queue", err, queueSettings)
			return
		}
	}
	r.syncMembers(ctx, id, m.MemberExtensionIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	r.refresh(ctx, &m, known(m.MemberExtensionIDs), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m callQueueModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, client.Account+"/extension/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral call queue", err, queueCreate)
	}
}

func (r *callQueueResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

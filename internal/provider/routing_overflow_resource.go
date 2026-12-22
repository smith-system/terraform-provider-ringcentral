package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &callQueueOverflowResource{}
	_ resource.ResourceWithImportState = &callQueueOverflowResource{}

	overflowRead  = access{"ReadAccounts", "CallQueueToCallQueue"}
	overflowWrite = access{"EditExtensions", "CallQueueToCallQueue"}
)

type callQueueOverflowResource struct{ resourceBase }

func newCallQueueOverflowResource() resource.Resource { return &callQueueOverflowResource{} }

type callQueueOverflowModel struct {
	ID               types.String `tfsdk:"id"`
	CallQueueID      types.String `tfsdk:"call_queue_id"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	OverflowQueueIDs types.List   `tfsdk:"overflow_queue_ids"`
}

func (r *callQueueOverflowResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_call_queue_overflow"
}

func (r *callQueueOverflowResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the overflow settings of a call queue: the other call queues whose members also " +
			"get the call when nobody in this queue answers in time.\n\n" +
			"Every call queue has these settings, so there is nothing to create or delete. Creating this resource " +
			"writes the settings. Destroying it turns overflow off and removes all overflow queues.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier of the resource, which is the call queue id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"call_queue_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the call queue whose calls overflow.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether overflow is on. Defaults to `true`.",
			},
			"overflow_queue_ids": schema.ListAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Identifiers of the call queues that take overflowing calls, in order.",
			},
		},
	}
}

func (m *callQueueOverflowModel) path() string {
	return client.Account + "/extension/" + m.CallQueueID.ValueString() + "/overflow-settings"
}

func (m *callQueueOverflowModel) fromAPI(api *client.CallQueueOverflow) {
	m.ID = m.CallQueueID
	m.Enabled = keepBool(api.Enabled, m.Enabled)
	ids := make([]attr.Value, 0, len(api.Items))
	for _, item := range api.Items {
		ids = append(ids, types.StringValue(string(item.ID)))
	}
	m.OverflowQueueIDs = types.ListValueMust(types.StringType, ids)
}

func (r *callQueueOverflowResource) write(ctx context.Context, m *callQueueOverflowModel, diags *diag.Diagnostics) {
	var ids []string
	diags.Append(m.OverflowQueueIDs.ElementsAs(ctx, &ids, false)...)
	if diags.HasError() {
		return
	}
	body := client.CallQueueOverflow{Enabled: boolPtr(m.Enabled), Items: []client.Ref{}}
	for _, id := range ids {
		body.Items = append(body.Items, client.Ref{ID: client.ID(id)})
	}
	var out client.CallQueueOverflow
	if err := r.client.Put(ctx, m.path(), client.GroupHeavy, body, &out); err != nil {
		addAPIError(diags, "update the RingCentral call queue overflow settings", err, overflowWrite)
		return
	}
	m.fromAPI(&out)
}

func (r *callQueueOverflowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m callQueueOverflowModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueOverflowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m callQueueOverflowModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.CallQueueOverflow
	if err := r.client.Get(ctx, m.path(), client.GroupHeavy, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral call queue overflow settings", err, overflowRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueOverflowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m callQueueOverflowModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callQueueOverflowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m callQueueOverflowModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	off := false
	body := client.CallQueueOverflow{Enabled: &off, Items: []client.Ref{}}
	err := r.client.Put(ctx, m.path(), client.GroupHeavy, body, nil)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "turn off the RingCentral call queue overflow", err, overflowWrite)
	}
}

func (r *callQueueOverflowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("call_queue_id"), req.ID)...)
}

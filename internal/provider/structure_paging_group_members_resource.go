package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &pagingGroupMembersResource{}
	_ resource.ResourceWithImportState = &pagingGroupMembersResource{}
)

type pagingGroupMembersResource struct{ resourceBase }

func newPagingGroupMembersResource() resource.Resource { return &pagingGroupMembersResource{} }

type pagingGroupMembersModel struct {
	ID            types.String `tfsdk:"id"`
	PagingGroupID types.String `tfsdk:"paging_group_id"`
	UserIDs       types.Set    `tfsdk:"user_ids"`
	DeviceIDs     types.Set    `tfsdk:"device_ids"`
}

func (r *pagingGroupMembersResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_paging_group_members"
}

func (r *pagingGroupMembersResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages who may page an existing paging-only group and which devices play its pages.\n\n" +
			"The paging-only group itself is an extension that this resource does not create or delete. Creating the " +
			"resource adopts the group and brings the configured lists in line. Destroying it removes the users and " +
			"devices that the resource manages from the group and leaves the group in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Same as `paging_group_id`.",
				PlanModifiers:       structureUseState(),
			},
			"paging_group_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Extension id of the paging-only group.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Extension ids of the users who may page the group. Left alone when the attribute " +
					"is not set. Set it to `[]` to remove all users.",
			},
			"device_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Ids of the paging devices and phones that play the pages of the group. Left alone " +
					"when the attribute is not set. Set it to `[]` to remove all devices.",
			},
		},
	}
}

var (
	pagingWrite       = access{"EditAccounts", "Groups"}
	pagingReadUsers   = access{"ReadAccounts", "ReadUserInfo"}
	pagingReadDevices = access{"ReadAccounts", "ReadCompanyDevices"}
)

func pagingPath(id, suffix string) string {
	return client.Account + "/paging-only-groups/" + id + "/" + suffix
}

// current reads the user and device ids of the group; a nil list was not asked for.
func (r *pagingGroupMembersResource) current(ctx context.Context, id string, users, devices bool, diags *diag.Diagnostics) (userIDs, deviceIDs []string, found bool) {
	var err error
	if users {
		if userIDs, err = structureListIDs(ctx, r.client, pagingPath(id, "users"), client.GroupLight); err != nil {
			if client.IsNotFound(err) {
				return nil, nil, false
			}
			addAPIError(diags, "list the users of the RingCentral paging group", err, pagingReadUsers)
		}
	}
	if devices {
		if deviceIDs, err = structureListIDs(ctx, r.client, pagingPath(id, "devices"), client.GroupLight); err != nil {
			if client.IsNotFound(err) {
				return nil, nil, false
			}
			addAPIError(diags, "list the devices of the RingCentral paging group", err, pagingReadDevices)
		}
	}
	return userIDs, deviceIDs, true
}

// apply brings the group in line with the wanted sets; an unknown or null set is left alone.
func (r *pagingGroupMembersResource) apply(ctx context.Context, id string, wantUsers, wantDevices types.Set, diags *diag.Diagnostics) {
	users, devices, found := r.current(ctx, id, true, known(wantDevices), diags)
	if !found {
		diags.AddError("RingCentral paging group not found", "No paging-only group with id "+id+" exists. This resource "+
			"manages the members of an existing group and does not create one.")
	}
	if diags.HasError() {
		return
	}
	var body client.PagingBulkAssign
	if known(wantUsers) {
		wanted := setStrings(ctx, wantUsers, diags)
		sort.Strings(wanted)
		body.AddedUserIDs, body.RemovedUserIDs = difference(wanted, users), difference(users, wanted)
	}
	if known(wantDevices) {
		wanted := setStrings(ctx, wantDevices, diags)
		sort.Strings(wanted)
		body.AddedDeviceIDs, body.RemovedDeviceIDs = difference(wanted, devices), difference(devices, wanted)
	}
	if len(body.AddedUserIDs)+len(body.RemovedUserIDs)+len(body.AddedDeviceIDs)+len(body.RemovedDeviceIDs) == 0 {
		return
	}
	if err := r.client.Post(ctx, pagingPath(id, "bulk-assign"), client.GroupHeavy, body, nil); err != nil {
		addAPIError(diags, "change the members of the RingCentral paging group", err, pagingWrite)
	}
}

func (r *pagingGroupMembersResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m pagingGroupMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.ID = m.PagingGroupID
	r.apply(ctx, m.ID.ValueString(), m.UserIDs, m.DeviceIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *pagingGroupMembersResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m pagingGroupMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importing := m.PagingGroupID.IsNull()
	m.PagingGroupID = m.ID
	users, devices, found := r.current(ctx, m.ID.ValueString(), true, importing || known(m.DeviceIDs), &resp.Diagnostics)
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if importing || known(m.UserIDs) {
		m.UserIDs = stringSet(users)
	}
	if importing || known(m.DeviceIDs) {
		m.DeviceIDs = stringSet(devices)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *pagingGroupMembersResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m pagingGroupMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, m.ID.ValueString(), m.UserIDs, m.DeviceIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *pagingGroupMembersResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m pagingGroupMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.ID.ValueString()
	users, devices, found := r.current(ctx, id, known(m.UserIDs), known(m.DeviceIDs), &resp.Diagnostics)
	if !found || resp.Diagnostics.HasError() {
		return
	}
	managedUsers, managedDevices := setStrings(ctx, m.UserIDs, &resp.Diagnostics), setStrings(ctx, m.DeviceIDs, &resp.Diagnostics)
	body := client.PagingBulkAssign{
		RemovedUserIDs:   difference(managedUsers, difference(managedUsers, users)),
		RemovedDeviceIDs: difference(managedDevices, difference(managedDevices, devices)),
	}
	if len(body.RemovedUserIDs)+len(body.RemovedDeviceIDs) == 0 {
		return
	}
	err := r.client.Post(ctx, pagingPath(id, "bulk-assign"), client.GroupHeavy, body, nil)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "remove the members of the RingCentral paging group", err, pagingWrite)
	}
}

func (r *pagingGroupMembersResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

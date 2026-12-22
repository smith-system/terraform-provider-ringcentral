package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure      = &callMonitoringGroupResource{}
	_ resource.ResourceWithImportState    = &callMonitoringGroupResource{}
	_ resource.ResourceWithValidateConfig = &callMonitoringGroupResource{}
)

type callMonitoringGroupResource struct{ resourceBase }

func newCallMonitoringGroupResource() resource.Resource { return &callMonitoringGroupResource{} }

type monitoringMemberModel struct {
	ExtensionID types.String `tfsdk:"extension_id"`
	Permissions types.Set    `tfsdk:"permissions"`
}

type callMonitoringGroupModel struct {
	ID      types.String            `tfsdk:"id"`
	Name    types.String            `tfsdk:"name"`
	Members []monitoringMemberModel `tfsdk:"members"`
}

func (r *callMonitoringGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_call_monitoring_group"
}

func (r *callMonitoringGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a call monitoring group: its name and who may monitor whom.\n\n" +
			"Members with the `Monitoring` permission can listen to the calls of members with the `Monitored` permission. " +
			"Destroying this resource deletes the group; the extensions themselves are not touched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the call monitoring group.",
				PlanModifiers:       structureUseState(),
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the group.",
			},
			"members": schema.SetNestedAttribute{
				Optional: true,
				MarkdownDescription: "Members of the group. Members are left alone when the attribute is not set. Set it " +
					"to `[]` to remove all members.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"extension_id": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Extension id of the member. RingCentral accepts user extensions only.",
						},
						"permissions": schema.SetAttribute{
							Required:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "What the member does in the group: `Monitoring`, `Monitored` or both.",
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
								setvalidator.ValueStringsAre(stringvalidator.OneOf("Monitoring", "Monitored")),
							},
						},
					},
				},
			},
		},
	}
}

var (
	monitoringWrite = access{"EditExtensions", "Groups"}
	monitoringRead  = access{"ReadAccounts", "ReadExtensions"}
)

const monitoringPath = client.Account + "/call-monitoring-groups"

func (r *callMonitoringGroupResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var members types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("members"), &members)...)
	if !known(members) {
		return
	}
	seen := map[string]bool{}
	for _, element := range members.Elements() {
		object, ok := element.(types.Object)
		if !ok {
			continue
		}
		id, ok := object.Attributes()["extension_id"].(types.String)
		if !ok || !known(id) {
			continue
		}
		if seen[id.ValueString()] {
			resp.Diagnostics.AddAttributeError(path.Root("members"), "Duplicate call monitoring group member",
				"Extension "+id.ValueString()+" is listed more than once. List each extension once, with all of its permissions.")
		}
		seen[id.ValueString()] = true
	}
}

// members returns the current members of a group as a map from extension id to sorted permissions.
func (r *callMonitoringGroupResource) members(ctx context.Context, id string) (map[string][]string, error) {
	records, err := client.List[client.MonitoringMember](ctx, r.client, monitoringPath+"/"+id+"/members", client.GroupMedium, 1000)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(records))
	for _, record := range records {
		sort.Strings(record.Permissions)
		out[string(record.ID)] = record.Permissions
	}
	return out, nil
}

func (r *callMonitoringGroupResource) syncMembers(ctx context.Context, m *callMonitoringGroupModel, diags *diag.Diagnostics) {
	if m.Members == nil {
		return
	}
	id := m.ID.ValueString()
	current, err := r.members(ctx, id)
	if err != nil {
		addAPIError(diags, "list the members of the RingCentral call monitoring group", err, monitoringRead)
		return
	}
	var body client.MonitoringBulkAssign
	wanted := map[string]bool{}
	for _, member := range m.Members {
		entry := client.MonitoringMember{ID: client.ID(member.ExtensionID.ValueString()), Permissions: setStrings(ctx, member.Permissions, diags)}
		sort.Strings(entry.Permissions)
		wanted[string(entry.ID)] = true
		switch have, ok := current[string(entry.ID)]; {
		case !ok:
			body.AddedExtensions = append(body.AddedExtensions, entry)
		case len(difference(have, entry.Permissions))+len(difference(entry.Permissions, have)) > 0:
			body.UpdatedExtensions = append(body.UpdatedExtensions, entry)
		}
	}
	for extensionID := range current {
		if !wanted[extensionID] {
			body.RemovedExtensions = append(body.RemovedExtensions, client.MonitoringMember{ID: client.ID(extensionID), Permissions: []string{}})
		}
	}
	for _, list := range [][]client.MonitoringMember{body.AddedExtensions, body.UpdatedExtensions, body.RemovedExtensions} {
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	}
	if len(body.AddedExtensions)+len(body.UpdatedExtensions)+len(body.RemovedExtensions) == 0 {
		return
	}
	if err := r.client.Post(ctx, monitoringPath+"/"+id+"/bulk-assign", client.GroupHeavy, body, nil); err != nil {
		addAPIError(diags, "change the members of the RingCentral call monitoring group", err, monitoringWrite)
	}
}

func (r *callMonitoringGroupResource) readMembers(ctx context.Context, m *callMonitoringGroupModel, diags *diag.Diagnostics) {
	current, err := r.members(ctx, m.ID.ValueString())
	if err != nil {
		addAPIError(diags, "list the members of the RingCentral call monitoring group", err, monitoringRead)
		return
	}
	ids := make([]string, 0, len(current))
	for id := range current {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	m.Members = make([]monitoringMemberModel, 0, len(ids))
	for _, id := range ids {
		m.Members = append(m.Members, monitoringMemberModel{ExtensionID: types.StringValue(id), Permissions: stringSet(current[id])})
	}
}

func (r *callMonitoringGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m callMonitoringGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.MonitoringGroup
	if err := r.client.Post(ctx, monitoringPath, client.GroupMedium, client.MonitoringGroup{Name: m.Name.ValueString()}, &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral call monitoring group", err, monitoringWrite)
		return
	}
	m.ID = types.StringValue(string(out.ID))
	m.Name = keepStr(out.Name, m.Name)
	r.syncMembers(ctx, &m, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callMonitoringGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m callMonitoringGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groups, err := client.List[client.MonitoringGroup](ctx, r.client, monitoringPath, client.GroupMedium, 1000)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the RingCentral call monitoring groups", err, monitoringRead)
		return
	}
	importing, found := m.Name.IsNull(), false
	for _, group := range groups {
		if string(group.ID) == m.ID.ValueString() {
			m.Name, found = keepStr(group.Name, m.Name), true
		}
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	if importing || m.Members != nil {
		r.readMembers(ctx, &m, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callMonitoringGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state callMonitoringGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !m.Name.Equal(state.Name) {
		body := client.MonitoringGroup{Name: m.Name.ValueString()}
		if err := r.client.Put(ctx, monitoringPath+"/"+m.ID.ValueString(), client.GroupMedium, body, nil); err != nil {
			addAPIError(&resp.Diagnostics, "rename the RingCentral call monitoring group", err, monitoringWrite)
			return
		}
	}
	r.syncMembers(ctx, &m, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callMonitoringGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m callMonitoringGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, monitoringPath+"/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral call monitoring group", err, monitoringWrite)
	}
}

func (r *callMonitoringGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

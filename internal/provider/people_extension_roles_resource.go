package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &extensionRolesResource{}
	_ resource.ResourceWithImportState = &extensionRolesResource{}
)

type extensionRolesResource struct{ resourceBase }

func newExtensionRolesResource() resource.Resource { return &extensionRolesResource{} }

type extensionRolesModel struct {
	ID          types.String `tfsdk:"id"`
	ExtensionID types.String `tfsdk:"extension_id"`
	RoleIDs     types.Set    `tfsdk:"role_ids"`
}

func (r *extensionRolesResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_roles"
}

func (r *extensionRolesResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the full list of roles assigned to one user.\n\n" +
			"Every user always has at least one role, so there is nothing to create or delete. Creating this resource " +
			"replaces the roles the user has now with `role_ids`. Destroying it only removes it from state and leaves " +
			"the roles as they are. Roles that are not listed are taken away from the user, so take care with the " +
			"user whose JWT the provider signs in with.\n\n" +
			"The RingCentral app needs the `RoleManagement` scope, which RingCentral grants on request.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Same as `extension_id`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"extension_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the user's extension.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role_ids": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Identifiers of every role the user has, standard or custom. At least one. The " +
					"`ringcentral_user_roles` data source lists the roles of the account.",
				Validators: []validator.Set{setvalidator.SizeAtLeast(1)},
			},
		},
	}
}

var (
	assignedRolesWrite = access{"RoleManagement", "EditAssignedRoles"}
	assignedRolesRead  = access{"ReadAccounts", "ReadAssignedRoles"}
)

func assignedRolesPath(extensionID string) string {
	return client.Account + "/extension/" + extensionID + "/assigned-role"
}

func (r *extensionRolesResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m extensionRolesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ids := setStrings(ctx, m.RoleIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.assign(ctx, m.ExtensionID.ValueString(), ids); err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("extension_id"), "RingCentral extension not found",
				"No extension has the id "+m.ExtensionID.ValueString()+".")
			return
		}
		addAPIError(&resp.Diagnostics, "assign the roles of the RingCentral user", err, assignedRolesWrite)
		return
	}
	m.ID = m.ExtensionID
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionRolesResource) assign(ctx context.Context, extensionID string, ids []string) error {
	sort.Strings(ids)
	body := client.AssignedRoles{Records: make([]client.AssignedRole, 0, len(ids))}
	for _, id := range ids {
		body.Records = append(body.Records, client.AssignedRole{ID: client.ID(id)})
	}
	return r.client.Put(ctx, assignedRolesPath(extensionID), client.GroupMedium, body, nil)
}

func (r *extensionRolesResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m extensionRolesModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.AssignedRoles
	if err := r.client.Get(ctx, assignedRolesPath(m.ID.ValueString()), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the roles of the RingCentral user", err, assignedRolesRead)
		return
	}
	ids := make([]string, 0, len(out.Records))
	for _, role := range out.Records {
		ids = append(ids, string(role.ID))
	}
	m.ExtensionID = m.ID
	m.RoleIDs = stringSet(ids)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionRolesResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m extensionRolesModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ids := setStrings(ctx, m.RoleIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.assign(ctx, m.ExtensionID.ValueString(), ids); err != nil {
		addAPIError(&resp.Diagnostics, "assign the roles of the RingCentral user", err, assignedRolesWrite)
		return
	}
	m.ID = m.ExtensionID
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionRolesResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Roles left in place",
		"A user must always have a role, so this resource never removes roles on destroy. It was removed from state and "+
			"the user keeps the roles assigned now.")
}

func (r *extensionRolesResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

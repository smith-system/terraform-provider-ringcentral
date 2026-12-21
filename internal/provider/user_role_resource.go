package provider

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &userRoleResource{}
	_ resource.ResourceWithImportState = &userRoleResource{}
)

type userRoleResource struct{ resourceBase }

func newUserRoleResource() resource.Resource { return &userRoleResource{} }

type userRoleModel struct {
	ID                     types.String `tfsdk:"id"`
	DisplayName            types.String `tfsdk:"display_name"`
	Description            types.String `tfsdk:"description"`
	SiteCompatible         types.Bool   `tfsdk:"site_compatible"`
	PermissionIDs          types.Set    `tfsdk:"permission_ids"`
	EffectivePermissionIDs types.Set    `tfsdk:"effective_permission_ids"`
	Scope                  types.String `tfsdk:"scope"`
}

func (r *userRoleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_role"
}

func (r *userRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a custom user role. Standard roles cannot be changed and are not managed here.\n\n" +
			"The RingCentral app needs the `RoleManagement` scope, which RingCentral grants on request.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the role.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"display_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the role as shown in the admin portal.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Description of the role.",
			},
			"site_compatible": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the role can be limited to sites.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"permission_ids": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Identifiers of the permissions the role grants, for example `ReadCallLog`. The " +
					"permission dictionary of the RingCentral API lists them.",
			},
			"effective_permission_ids": schema.SetAttribute{
				Computed:    true,
				ElementType: types.StringType,
				MarkdownDescription: "All permissions RingCentral reports for the role, including any it adds on top of " +
					"`permission_ids`.",
			},
			"scope": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Range of objects the role applies to, as reported by RingCentral.",
			},
		},
	}
}

var (
	roleWrite = access{"RoleManagement", "EditUserRoles"}
	roleRead  = access{"ReadAccounts", "ReadUserRoles"}
)

const rolePath = client.Account + "/user-role"

func roleBody(ctx context.Context, m *userRoleModel) client.UserRole {
	role := client.UserRole{
		DisplayName:    m.DisplayName.ValueString(),
		Description:    m.Description.ValueString(),
		SiteCompatible: boolPtr(m.SiteCompatible),
	}
	var ids []string
	_ = m.PermissionIDs.ElementsAs(ctx, &ids, false)
	for _, id := range ids {
		role.Permissions = append(role.Permissions, client.Permission{ID: client.ID(id)})
	}
	return role
}

func (m *userRoleModel) fromAPI(ctx context.Context, api *client.UserRole) {
	importing := m.DisplayName.IsNull()
	m.ID = keepStr(string(api.ID), m.ID)
	m.DisplayName = keepStr(api.DisplayName, m.DisplayName)
	m.Description = strOrNull(api.Description)
	m.SiteCompatible = keepBool(api.SiteCompatible, m.SiteCompatible)
	m.Scope = strOrNull(api.Scope)

	effective := make([]string, 0, len(api.Permissions))
	for _, p := range api.Permissions {
		effective = append(effective, string(p.ID))
	}
	m.EffectivePermissionIDs = stringSet(effective)
	if importing {
		m.PermissionIDs = stringSet(append([]string{}, effective...))
		return
	}
	var wanted []string
	_ = m.PermissionIDs.ElementsAs(ctx, &wanted, false)
	if missing := difference(wanted, effective); len(missing) > 0 {
		m.PermissionIDs = stringSet(difference(wanted, missing))
	}
}

func (r *userRoleResource) findID(ctx context.Context, header http.Header, name string) string {
	if loc := header.Get("Location"); loc != "" {
		return loc[strings.LastIndex(loc, "/")+1:]
	}
	roles, err := client.List[client.UserRole](ctx, r.client, client.WithQuery(rolePath, url.Values{"custom": {"true"}}), client.GroupMedium, 1000)
	if err != nil {
		return ""
	}
	for _, role := range roles {
		if role.DisplayName == name {
			return string(role.ID)
		}
	}
	return ""
}

func (r *userRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m userRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.UserRole
	header, err := r.client.Do(ctx, http.MethodPost, rolePath, client.GroupMedium, roleBody(ctx, &m), &out)
	if err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral user role", err, roleWrite)
		return
	}
	id := string(out.ID)
	if id == "" {
		id = r.findID(ctx, header, m.DisplayName.ValueString())
	}
	if id == "" {
		resp.Diagnostics.AddError("Unable to find the new RingCentral user role",
			"The role was created, but RingCentral did not return its id and no custom role with this display name was found. "+
				"Import the role by id to manage it.")
		return
	}
	m.ID = types.StringValue(id)
	if err := r.client.Get(ctx, rolePath+"/"+id, client.GroupLight, &out); err != nil {
		addAPIError(&resp.Diagnostics, "read the new RingCentral user role", err, roleRead)
		out = client.UserRole{}
	}
	m.fromAPI(ctx, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m userRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.UserRole
	if err := r.client.Get(ctx, rolePath+"/"+m.ID.ValueString(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral user role", err, roleRead)
		return
	}
	m.fromAPI(ctx, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m userRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	target := rolePath + "/" + m.ID.ValueString()
	if err := r.client.Put(ctx, target, client.GroupMedium, roleBody(ctx, &m), nil); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral user role", err, roleWrite)
		return
	}
	var out client.UserRole
	if err := r.client.Get(ctx, target, client.GroupLight, &out); err != nil {
		addAPIError(&resp.Diagnostics, "read the RingCentral user role", err, roleRead)
		return
	}
	m.fromAPI(ctx, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m userRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, rolePath+"/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral user role", err, roleWrite)
	}
}

func (r *userRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

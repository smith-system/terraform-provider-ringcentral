package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &customFieldResource{}
	_ resource.ResourceWithImportState = &customFieldResource{}
)

type customFieldResource struct{ resourceBase }

func newCustomFieldResource() resource.Resource { return &customFieldResource{} }

type customFieldModel struct {
	ID          types.String `tfsdk:"id"`
	Category    types.String `tfsdk:"category"`
	DisplayName types.String `tfsdk:"display_name"`
}

func (r *customFieldResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_field"
}

func (r *customFieldResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a custom field definition: an extra field that the account adds to its users.\n\n" +
			"This resource manages the definition only, not the value each user has in the field. Destroying it deletes " +
			"the field together with the values stored in it for every user.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the custom field.",
				PlanModifiers:       structureUseState(),
			},
			"category": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Kind of object the field is attached to. RingCentral supports `User` only, which is the default. Changing it replaces the field.",
				Default:             stringdefault.StaticString("User"),
				Validators:          []validator.String{stringvalidator.OneOf("User")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"display_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the field as shown in the admin portal.",
			},
		},
	}
}

var (
	customFieldWrite = access{"EditAccounts", "Users"}
	customFieldRead  = access{"ReadAccounts", "ReadUserInfo"}
)

const customFieldPath = client.Account + "/custom-fields"

func (m *customFieldModel) fromAPI(api *client.CustomField) {
	m.ID = keepStr(string(api.ID), m.ID)
	m.Category = keepStr(api.Category, m.Category)
	m.DisplayName = keepStr(api.DisplayName, m.DisplayName)
}

func (r *customFieldResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m customFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.CustomField{Category: m.Category.ValueString(), DisplayName: m.DisplayName.ValueString()}
	var out client.CustomField
	if err := r.client.Post(ctx, customFieldPath, client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral custom field", err, customFieldWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *customFieldResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m customFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fields, err := client.List[client.CustomField](ctx, r.client, customFieldPath, client.GroupLight, 0)
	if err != nil {
		addAPIError(&resp.Diagnostics, "list the RingCentral custom fields", err, customFieldRead)
		return
	}
	for _, field := range fields {
		if string(field.ID) == m.ID.ValueString() {
			m.fromAPI(&field)
			resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *customFieldResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m customFieldModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.CustomField
	body := client.CustomField{DisplayName: m.DisplayName.ValueString()}
	if err := r.client.Put(ctx, customFieldPath+"/"+m.ID.ValueString(), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral custom field", err, customFieldWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *customFieldResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m customFieldModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, customFieldPath+"/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral custom field", err, customFieldWrite)
	}
}

func (r *customFieldResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

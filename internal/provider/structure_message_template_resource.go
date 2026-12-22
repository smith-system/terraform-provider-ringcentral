package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &messageTemplateResource{}
	_ resource.ResourceWithImportState = &messageTemplateResource{}
)

type messageTemplateResource struct{ resourceBase }

func newMessageTemplateResource() resource.Resource { return &messageTemplateResource{} }

type messageTemplateModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	Text        types.String `tfsdk:"text"`
	SiteID      types.String `tfsdk:"site_id"`
	Scope       types.String `tfsdk:"scope"`
}

func (r *messageTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_message_template"
}

func (r *messageTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a company text message template: a canned text that users can pick when they " +
			"write a text message.\n\n" +
			"RingCentral allows at most 50 company templates. Templates that users keep for themselves are not managed " +
			"here. Destroying this resource deletes the template.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the template.",
				PlanModifiers:       structureUseState(),
			},
			"display_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the template.",
			},
			"text": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Text of the template, at most 1000 characters. RingCentral counts emoji and other " +
					"characters outside the basic plane as two.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 1000)},
			},
			"site_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Identifier of the site the template belongs to, on multi-site accounts. Defaults " +
					"to `main-site`. Sent only when set in the configuration.",
				PlanModifiers: structureUseState(),
			},
			"scope": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Level the template is available on, as reported by RingCentral: `Company`.",
				PlanModifiers:       structureUseState(),
			},
		},
	}
}

var (
	templateWrite = access{"EditAccounts", "company text message template (RingCentral documents no permission id)"}
	templateRead  = access{"ReadAccounts", "company text message template (RingCentral documents no permission id)"}
)

const templatePath = client.Account + "/message-store-templates"

func (m *messageTemplateModel) body(site types.String) client.MessageTemplate {
	return client.MessageTemplate{
		DisplayName: m.DisplayName.ValueString(),
		Body:        &client.MessageTemplateBody{Text: m.Text.ValueString()},
		Site:        refOrNil(site),
	}
}

func (m *messageTemplateModel) fromAPI(api *client.MessageTemplate) {
	m.ID = keepStr(string(api.ID), m.ID)
	m.DisplayName = keepStr(api.DisplayName, m.DisplayName)
	if api.Body != nil {
		m.Text = keepStr(api.Body.Text, m.Text)
	}
	m.SiteID = keepStr(structureRefID(api.Site), m.SiteID)
	m.Scope = keepStr(api.Scope, m.Scope)
}

func (r *messageTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m messageTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.MessageTemplate
	if err := r.client.Post(ctx, templatePath, client.GroupMedium, m.body(m.SiteID), &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral message template", err, templateWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *messageTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m messageTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.MessageTemplate
	if err := r.client.Get(ctx, templatePath+"/"+m.ID.ValueString(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral message template", err, templateRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *messageTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m messageTemplateModel
	var site types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("site_id"), &site)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.MessageTemplate
	body := m.body(structureConfigured(m.SiteID, site))
	if err := r.client.Put(ctx, templatePath+"/"+m.ID.ValueString(), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral message template", err, templateWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *messageTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m messageTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, templatePath+"/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral message template", err, templateWrite)
	}
}

func (r *messageTemplateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

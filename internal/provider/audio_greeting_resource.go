package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.ResourceWithConfigure   = &greetingResource{}
	_ resource.ResourceWithImportState = &greetingResource{}
)

type greetingResource struct{ resourceBase }

func newGreetingResource() resource.Resource { return &greetingResource{} }

type greetingModel struct {
	ID              types.String `tfsdk:"id"`
	ExtensionID     types.String `tfsdk:"extension_id"`
	Type            types.String `tfsdk:"type"`
	AnsweringRuleID types.String `tfsdk:"answering_rule_id"`
	Source          types.String `tfsdk:"source"`
	SourceHash      types.String `tfsdk:"source_hash"`
	ContentType     types.String `tfsdk:"content_type"`
	ContentURI      types.String `tfsdk:"content_uri"`
	URI             types.String `tfsdk:"uri"`
}

func (r *greetingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_greeting"
}

func (r *greetingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Uploads a custom greeting for an extension, such as a user, a call queue or an IVR menu, " +
			"and applies it to one of the answering rules of that extension.\n\n" +
			"Create uploads the file. RingCentral has no call that changes or deletes a custom greeting. Every change " +
			"to the content of `source` or to another attribute uploads a new greeting with a new `id` and applies " +
			"it to the answering rule. Destroy removes the greeting from state only and leaves " +
			"the upload in the account; choose another greeting on the answering rule to stop using it.\n\n" +
			"The audio cannot be read back. After an import the state has no `source_hash`, so the next apply records " +
			"the hash of the local file without uploading it. From then on the file is uploaded again only when its " +
			"content changes.\n\n" +
			"Company greetings are not covered. RingCentral can create one, but has no call that reads it back or " +
			"deletes it, so the provider could not tell whether it still exists.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the greeting.",
				PlanModifiers:       useState,
			},
			"extension_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the extension the greeting belongs to.",
				PlanModifiers:       replace,
			},
			"type": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "When the greeting is played: `Introductory`, `Announcement`, `ConnectingMessage`, " +
					"`ConnectingAudio`, `Voicemail`, `Unavailable`, `HoldMusic` or `TemplateGreeting`.",
				Validators: []validator.String{stringvalidator.OneOf("Introductory", "Announcement", "ConnectingMessage",
					"ConnectingAudio", "Voicemail", "Unavailable", "HoldMusic", "TemplateGreeting")},
				PlanModifiers: replace,
			},
			"answering_rule_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Identifier of the answering rule of the extension that the greeting is applied to: " +
					"`business-hours-rule`, `after-hours-rule` or the `id` of a `ringcentral_answering_rule`.",
				PlanModifiers: replace,
			},
			"source": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: audioSourceDescription,
				Validators:          []validator.String{audioSourceValidator{}},
			},
			"source_hash": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: audioHashDescription,
				PlanModifiers:       []planmodifier.String{audioHashModifier{}},
			},
			"content_type": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Media type of the audio as reported by RingCentral. The upload is sent as `audio/mpeg` " +
					"for `.mp3` and `audio/wav` for `.wav`.",
				PlanModifiers: useState,
			},
			"content_uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Link to the audio content of the greeting.",
				PlanModifiers:       useState,
			},
			"uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Link to the greeting in the RingCentral API.",
				PlanModifiers:       useState,
			},
		},
	}
}

var (
	greetingWrite = access{"EditExtensions", "EditUserAnsweringRules"}
	greetingRead  = access{"ReadAccounts", "ReadUserInfo"}
)

func greetingPath(m *greetingModel) string {
	return client.Account + "/extension/" + m.ExtensionID.ValueString() + "/greeting"
}

// fromAPI keeps a configured type and rule, because a greeting cannot change after upload.
func (m *greetingModel) fromAPI(api *client.CustomGreeting) {
	m.ID = keepStr(string(api.ID), m.ID)
	if !known(m.Type) {
		m.Type = strOrNull(api.Type)
	}
	if !known(m.AnsweringRuleID) {
		m.AnsweringRuleID = types.StringNull()
		if api.AnsweringRule != nil {
			m.AnsweringRuleID = idOrNull(api.AnsweringRule.ID)
		}
	}
	m.ContentType = keepStr(api.ContentType, m.ContentType)
	m.ContentURI = keepStr(api.ContentURI, m.ContentURI)
	m.URI = keepStr(api.URI, m.URI)
}

func (r *greetingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m greetingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	file := loadPlannedAudio(m.Source, m.SourceHash, &resp.Diagnostics)
	if file == nil {
		return
	}
	var out client.CustomGreeting
	err := r.client.PostMultipart(ctx, greetingPath(&m), client.GroupHeavy,
		[]client.FormPart{
			{Name: "type", Text: m.Type.ValueString()},
			{Name: "answeringRuleId", Text: m.AnsweringRuleID.ValueString()},
		},
		client.FormFile{Field: "binary", Filename: file.name, ContentType: file.contentType, Content: file.content}, &out)
	if err != nil {
		addAPIError(&resp.Diagnostics, "upload the RingCentral greeting", err, greetingWrite)
		return
	}
	if out.ID == "" {
		resp.Diagnostics.AddError("Unable to find the new RingCentral greeting",
			"The file was uploaded, but RingCentral did not return the id of the greeting. Import the greeting by id to manage it.")
		return
	}
	m.SourceHash = types.StringValue(file.hash)
	m.ContentType = keepStr(out.ContentType, types.StringValue(file.contentType))
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *greetingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m greetingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.CustomGreeting
	if err := r.client.Get(ctx, greetingPath(&m)+"/"+m.ID.ValueString(), client.GroupMedium, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral greeting", err, greetingRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *greetingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, prior greetingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.SourceHash = settleAudioHash(m.Source, m.SourceHash, prior.SourceHash, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	m.fromAPI(&client.CustomGreeting{})
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *greetingResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Greeting left in place",
		"RingCentral has no call that deletes a custom greeting. The resource was removed from state and the upload was left in the account.")
}

func (r *greetingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ext, id, ok := strings.Cut(req.ID, "/")
	if !ok || ext == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import id", "Use the form <extension_id>/<greeting_id>.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("extension_id"), ext)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

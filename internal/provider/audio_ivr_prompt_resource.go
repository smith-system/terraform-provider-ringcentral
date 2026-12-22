package provider

import (
	"context"
	"path/filepath"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

func init() {
	extraResources = append(extraResources, newIVRPromptResource, newGreetingResource)
}

var (
	_ resource.ResourceWithConfigure   = &audioPromptResource{}
	_ resource.ResourceWithImportState = &audioPromptResource{}
)

type audioPromptResource struct{ resourceBase }

func newIVRPromptResource() resource.Resource { return &audioPromptResource{} }

type audioPromptModel struct {
	ID          types.String `tfsdk:"id"`
	Source      types.String `tfsdk:"source"`
	SourceHash  types.String `tfsdk:"source_hash"`
	Filename    types.String `tfsdk:"filename"`
	ContentType types.String `tfsdk:"content_type"`
	ContentURI  types.String `tfsdk:"content_uri"`
	URI         types.String `tfsdk:"uri"`
}

func (r *audioPromptResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ivr_prompt"
}

func (r *audioPromptResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Uploads an audio file as an IVR prompt, so that `ringcentral_ivr_menu` can play it by putting " +
			"the prompt `id` in `prompt.audio_id`.\n\n" +
			"Create uploads the file. RingCentral can rename a prompt but cannot replace its audio, so a change to the " +
			"content of `source` deletes the prompt and uploads a new one with a new `id`. By default the old prompt is " +
			"deleted first; set `create_before_destroy` in a `lifecycle` block when a menu must never point at a deleted " +
			"prompt. Destroy deletes the prompt from the account.\n\n" +
			"The audio cannot be read back. After an import the state has no `source_hash`, so the next apply records " +
			"the hash of the local file without uploading it. From then on the file is uploaded again only when its " +
			"content changes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the prompt. Use it as `prompt.audio_id` of an IVR menu.",
				PlanModifiers:       useState,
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
			"filename": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Name of the prompt as shown in the admin portal. Defaults to the file name of `source`. " +
					"A change renames the prompt in place.",
				PlanModifiers: []planmodifier.String{audioFilenameModifier{}},
			},
			"content_type": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "Media type of the audio as reported by RingCentral. The upload is sent as `audio/mpeg` " +
					"for `.mp3` and `audio/wav` for `.wav`.",
				PlanModifiers: useState,
			},
			"content_uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Link to the audio content of the prompt.",
				PlanModifiers:       useState,
			},
			"uri": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Link to the prompt in the RingCentral API.",
				PlanModifiers:       useState,
			},
		},
	}
}

var (
	promptWrite = access{"EditAccounts", "EditCompanyGreetings"}
	promptRead  = access{"ReadAccounts", "ReadCompanyGreetings"}
)

const promptPath = client.Account + "/ivr-prompts"

func (m *audioPromptModel) fromAPI(api *client.PromptInfo) {
	m.ID = keepStr(string(api.ID), m.ID)
	m.Filename = keepStr(api.Filename, m.Filename)
	m.ContentType = keepStr(api.ContentType, m.ContentType)
	m.ContentURI = keepStr(api.ContentURI, m.ContentURI)
	m.URI = keepStr(api.URI, m.URI)
}

func (r *audioPromptResource) rename(ctx context.Context, id, name string, out *client.PromptInfo) error {
	return r.client.Put(ctx, promptPath+"/"+id, client.GroupMedium, client.PromptRename{Filename: name}, out)
}

func (r *audioPromptResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m audioPromptModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	file := loadPlannedAudio(m.Source, m.SourceHash, &resp.Diagnostics)
	if file == nil {
		return
	}
	name := file.name
	if known(m.Filename) {
		name = m.Filename.ValueString()
	}
	var out client.PromptInfo
	err := r.client.PostMultipart(ctx, promptPath, client.GroupHeavy,
		[]client.FormPart{{Name: "name", Text: name}},
		client.FormFile{Field: "attachment", Filename: file.name, ContentType: file.contentType, Content: file.content}, &out)
	if err != nil {
		addAPIError(&resp.Diagnostics, "upload the RingCentral IVR prompt", err, promptWrite)
		return
	}
	if out.ID == "" {
		resp.Diagnostics.AddError("Unable to find the new RingCentral IVR prompt",
			"The file was uploaded, but RingCentral did not return the id of the prompt. Import the prompt by id to manage it.")
		return
	}
	m.SourceHash = types.StringValue(file.hash)
	m.ContentType = keepStr(out.ContentType, types.StringValue(file.contentType))
	m.fromAPI(&out)
	if out.Filename != name {
		if err := r.rename(ctx, string(out.ID), name, &out); err != nil {
			addAPIError(&resp.Diagnostics, "name the new RingCentral IVR prompt", err, promptWrite)
		} else {
			m.fromAPI(&out)
			m.Filename = types.StringValue(name)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *audioPromptResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m audioPromptModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.PromptInfo
	if err := r.client.Get(ctx, promptPath+"/"+m.ID.ValueString(), client.GroupMedium, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral IVR prompt", err, promptRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *audioPromptResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, prior audioPromptModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m.SourceHash = settleAudioHash(m.Source, m.SourceHash, prior.SourceHash, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	name := m.Filename
	if !known(name) {
		name = types.StringValue(filepath.Base(m.Source.ValueString()))
	}
	var out client.PromptInfo
	if !name.Equal(prior.Filename) {
		if err := r.rename(ctx, m.ID.ValueString(), name.ValueString(), &out); err != nil {
			addAPIError(&resp.Diagnostics, "rename the RingCentral IVR prompt", err, promptWrite)
			return
		}
	}
	m.fromAPI(&out)
	m.Filename = name
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *audioPromptResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m audioPromptModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, promptPath+"/"+m.ID.ValueString(), client.GroupHeavy)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral IVR prompt", err, promptWrite)
	}
}

func (r *audioPromptResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

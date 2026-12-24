package provider

import (
	"context"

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
	_ resource.ResourceWithConfigure   = &ivrMenuResource{}
	_ resource.ResourceWithImportState = &ivrMenuResource{}
)

type ivrMenuResource struct{ resourceBase }

func newIVRMenuResource() resource.Resource { return &ivrMenuResource{} }

type ivrPromptModel struct {
	Mode       types.String `tfsdk:"mode"`
	AudioID    types.String `tfsdk:"audio_id"`
	Text       types.String `tfsdk:"text"`
	LanguageID types.String `tfsdk:"language_id"`
}

type ivrActionModel struct {
	Input       types.String `tfsdk:"input"`
	Action      types.String `tfsdk:"action"`
	ExtensionID types.String `tfsdk:"extension_id"`
	PhoneNumber types.String `tfsdk:"phone_number"`
}

type ivrMenuModel struct {
	ID              types.String     `tfsdk:"id"`
	Name            types.String     `tfsdk:"name"`
	ExtensionNumber types.String     `tfsdk:"extension_number"`
	SiteID          types.String     `tfsdk:"site_id"`
	Prompt          *ivrPromptModel  `tfsdk:"prompt"`
	Actions         []ivrActionModel `tfsdk:"actions"`
}

func (r *ivrMenuResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ivr_menu"
}

func (r *ivrMenuResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an IVR menu: its prompt and what each key press does.\n\n" +
			"The account needs multi-level IVR enabled. An IVR menu is an extension of type `IvrMenu`; the IVR API has " +
			"no delete call, so destroying this resource deletes the menu through the extension API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the IVR menu, which is also its extension id.",
				PlanModifiers:       useState,
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the IVR menu.",
			},
			"extension_number": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Extension number of the menu. RingCentral picks one when left out.",
				PlanModifiers:       useState,
			},
			"site_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Identifier of the site the menu belongs to. Defaults to the main site.",
				PlanModifiers:       useState,
			},
			"prompt": schema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "What callers hear. Left alone when the block is not set.",
				Attributes: map[string]schema.Attribute{
					"mode": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "`Audio` to play an uploaded IVR prompt, `TextToSpeech` to read out `text`.",
						Validators:          []validator.String{stringvalidator.OneOf("Audio", "TextToSpeech")},
					},
					"audio_id": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Identifier of an uploaded IVR prompt, for `Audio` mode.",
					},
					"text": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Text to read out, for `TextToSpeech` mode.",
					},
					"language_id": schema.StringAttribute{
						Optional:            true,
						Computed:            true,
						PlanModifiers:       []planmodifier.String{keepBlockState()},
						MarkdownDescription: "Identifier of the text to speech language. RingCentral picks the default when left out.",
					},
				},
			},
			"actions": schema.SetNestedAttribute{
				Optional:            true,
				MarkdownDescription: "What each key press does. Left alone when the attribute is not set.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"input": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "The key: `1` to `9`, `0`, `Star`, `Hash` or `NoInput`.",
						},
						"action": schema.StringAttribute{
							Required: true,
							MarkdownDescription: "One of `Connect`, `Voicemail`, `DialByName`, `Transfer`, `Repeat`, `ReturnToRoot`, " +
								"`ReturnToPrevious`, `Disconnect`, `ReturnToTopLevelMenu`, `DoNothing` or `ConnectToOperator`.",
							Validators: []validator.String{stringvalidator.OneOf("Connect", "Voicemail", "DialByName", "Transfer",
								"Repeat", "ReturnToRoot", "ReturnToPrevious", "Disconnect", "ReturnToTopLevelMenu", "DoNothing",
								"ConnectToOperator")},
						},
						"extension_id": schema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Extension to connect to, for `Connect` and `Voicemail`.",
						},
						"phone_number": schema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "External number in E.164 format, for `Transfer`.",
						},
					},
				},
			},
		},
	}
}

var (
	ivrWrite = access{"EditAccounts", "AutoReceptionist"}
	ivrRead  = access{"ReadAccounts", "AutoReceptionist"}
)

func (m *ivrMenuModel) toAPI() client.IVRMenu {
	body := client.IVRMenu{Name: m.Name.ValueString()}
	if known(m.ExtensionNumber) {
		body.ExtensionNumber = m.ExtensionNumber.ValueString()
	}
	body.Site = refOrNil(m.SiteID)
	if p := m.Prompt; p != nil {
		body.Prompt = &client.IVRPrompt{
			Mode:     p.Mode.ValueString(),
			Audio:    refOrNil(p.AudioID),
			Text:     p.Text.ValueString(),
			Language: refOrNil(p.LanguageID),
		}
	}
	if m.Actions != nil {
		actions := make([]client.IVRAction, 0, len(m.Actions))
		for _, a := range m.Actions {
			actions = append(actions, client.IVRAction{
				Input:       a.Input.ValueString(),
				Action:      a.Action.ValueString(),
				Extension:   refOrNil(a.ExtensionID),
				PhoneNumber: a.PhoneNumber.ValueString(),
			})
		}
		body.Actions = &actions
	}
	return body
}

func (m *ivrMenuModel) fromAPI(api *client.IVRMenu) {
	importing := m.Name.IsNull()
	m.ID = keepStr(string(api.ID), m.ID)
	m.Name = keepStr(api.Name, m.Name)
	m.ExtensionNumber = keepStr(api.ExtensionNumber, m.ExtensionNumber)
	site := ""
	if api.Site != nil {
		site = string(api.Site.ID)
	}
	m.SiteID = keepStr(site, m.SiteID)

	if p := api.Prompt; p != nil && (importing || m.Prompt != nil) {
		prior := m.Prompt
		if prior == nil {
			prior = &ivrPromptModel{}
		}
		next := &ivrPromptModel{
			Mode:       keepStr(p.Mode, prior.Mode),
			AudioID:    types.StringNull(),
			Text:       strOrNull(p.Text),
			LanguageID: keepStr("", prior.LanguageID),
		}
		if p.Audio != nil {
			next.AudioID = idOrNull(p.Audio.ID)
		}
		if p.Language != nil {
			next.LanguageID = keepStr(string(p.Language.ID), prior.LanguageID)
		}
		m.Prompt = next
	} else if m.Prompt != nil {
		m.Prompt.LanguageID = keepStr("", m.Prompt.LanguageID)
	}

	if api.Actions != nil && (importing || m.Actions != nil) {
		actions := make([]ivrActionModel, 0, len(*api.Actions))
		for _, a := range *api.Actions {
			item := ivrActionModel{
				Input:       types.StringValue(a.Input),
				Action:      types.StringValue(a.Action),
				ExtensionID: types.StringNull(),
				PhoneNumber: strOrNull(a.PhoneNumber),
			}
			if a.Extension != nil {
				item.ExtensionID = idOrNull(a.Extension.ID)
			}
			actions = append(actions, item)
		}
		if len(actions) > 0 || m.Actions != nil {
			m.Actions = actions
		}
	}
}

func (r *ivrMenuResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m ivrMenuModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.IVRMenu
	if err := r.client.Post(ctx, client.Account+"/ivr-menus", client.GroupHeavy, m.toAPI(), &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral IVR menu", err, ivrWrite)
		return
	}
	m.fromAPI(&out)
	var planned ivrMenuModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planned)...)
	keepPlanned(&planned, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *ivrMenuResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m ivrMenuModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.IVRMenu
	if err := r.client.Get(ctx, client.Account+"/ivr-menus/"+m.ID.ValueString(), client.GroupMedium, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral IVR menu", err, ivrRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *ivrMenuResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m ivrMenuModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.IVRMenu
	if err := r.client.Put(ctx, client.Account+"/ivr-menus/"+m.ID.ValueString(), client.GroupMedium, m.toAPI(), &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral IVR menu", err, ivrWrite)
		return
	}
	m.fromAPI(&out)
	var planned ivrMenuModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &planned)...)
	keepPlanned(&planned, &m)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *ivrMenuResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m ivrMenuModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, client.Account+"/extension/"+m.ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral IVR menu", err, access{"EditAccounts", "AddRemoveUsers"})
	}
}

func (r *ivrMenuResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

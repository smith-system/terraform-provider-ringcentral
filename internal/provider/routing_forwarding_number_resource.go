package provider

import (
	"context"
	"strings"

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
	_ resource.ResourceWithConfigure      = &forwardingNumberResource{}
	_ resource.ResourceWithImportState    = &forwardingNumberResource{}
	_ resource.ResourceWithModifyPlan     = &forwardingNumberResource{}
	_ resource.ResourceWithValidateConfig = &forwardingNumberResource{}

	forwardingNumberRead  = access{"ReadAccounts", "ReadUserForwardingFlipNumbers"}
	forwardingNumberWrite = access{"EditExtensions", "EditUserForwardingFlipNumbers"}
)

const forwardingTypeOther = "Other"

type forwardingNumberResource struct{ resourceBase }

func newForwardingNumberResource() resource.Resource { return &forwardingNumberResource{} }

type forwardingNumberModel struct {
	ID          types.String `tfsdk:"id"`
	ExtensionID types.String `tfsdk:"extension_id"`
	PhoneNumber types.String `tfsdk:"phone_number"`
	Label       types.String `tfsdk:"label"`
	Type        types.String `tfsdk:"type"`
}

func (r *forwardingNumberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_forwarding_number"
}

func (r *forwardingNumberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a forwarding number of an extension: an outside phone number, such as a mobile " +
			"phone, that the extension's calls can ring. Use its `id` in the `forwarding` settings of an answering rule. " +
			"Destroying this resource deletes the forwarding number.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the forwarding number.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"extension_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the extension the forwarding number belongs to.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"phone_number": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The phone number in E.164 format, for example `+15555550123`.",
			},
			"label": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Title of the forwarding number. Can only be set when `type` is `Other`: for the " +
					"other types RingCentral names the number after its type.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(forwardingTypeOther),
				MarkdownDescription: "Kind of phone: `Home`, `Mobile`, `Work` or `Other`. Defaults to `Other`.",
				Validators:          []validator.String{stringvalidator.OneOf("Home", "Mobile", "Work", forwardingTypeOther)},
			},
		},
	}
}

func (r *forwardingNumberResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m forwardingNumberModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if known(m.Label) && known(m.Type) && m.Type.ValueString() != forwardingTypeOther {
		resp.Diagnostics.AddAttributeError(path.Root("label"), "label needs type Other",
			"RingCentral ignores the label of a forwarding number whose type is "+m.Type.ValueString()+
				". Remove label, or set type to Other.")
	}
}

// ModifyPlan makes the label follow a change of type when the label is not configured.
func (r *forwardingNumberResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var config, plan, state forwardingNumberModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Label.IsNull() && !plan.Type.Equal(state.Type) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("label"), types.StringUnknown())...)
	}
}

func (m *forwardingNumberModel) collection() string {
	return client.Account + "/extension/" + m.ExtensionID.ValueString() + "/forwarding-number"
}

func (m *forwardingNumberModel) path() string { return m.collection() + "/" + m.ID.ValueString() }

func (m *forwardingNumberModel) toAPI(label types.String) client.ForwardingNumber {
	return client.ForwardingNumber{PhoneNumber: m.PhoneNumber.ValueString(), Type: m.Type.ValueString(), Label: label.ValueString()}
}

func (m *forwardingNumberModel) fromAPI(api *client.ForwardingNumber) {
	if api.ID != "" {
		m.ID = idOrNull(api.ID)
	}
	m.PhoneNumber = keepStr(api.PhoneNumber, m.PhoneNumber)
	m.Label = keepStr(api.Label, m.Label)
	m.Type = keepStr(api.Type, m.Type)
}

func (r *forwardingNumberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m, config forwardingNumberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.ForwardingNumber
	if err := r.client.Post(ctx, m.collection(), client.GroupMedium, m.toAPI(config.Label), &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral forwarding number", err, forwardingNumberWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *forwardingNumberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m forwardingNumberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.ForwardingNumber
	if err := r.client.Get(ctx, m.path(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral forwarding number", err, forwardingNumberRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *forwardingNumberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, config forwardingNumberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.ForwardingNumber
	if err := r.client.Put(ctx, m.path(), client.GroupMedium, m.toAPI(config.Label), &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral forwarding number", err, forwardingNumberWrite)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *forwardingNumberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m forwardingNumberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, m.path(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral forwarding number", err, forwardingNumberWrite)
	}
}

func (r *forwardingNumberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	extension, id, ok := strings.Cut(req.ID, "/")
	if !ok || extension == "" || id == "" {
		resp.Diagnostics.AddError("Invalid import id", "Use the form <extension_id>/<forwarding_number_id>.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("extension_id"), extension)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

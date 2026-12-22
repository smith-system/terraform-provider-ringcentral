package provider

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &phoneNumberAssignmentResource{}
	_ resource.ResourceWithImportState = &phoneNumberAssignmentResource{}
)

type phoneNumberAssignmentResource struct{ resourceBase }

func newPhoneNumberAssignmentResource() resource.Resource { return &phoneNumberAssignmentResource{} }

type phoneNumberAssignmentModel struct {
	ID            types.String `tfsdk:"id"`
	PhoneNumberID types.String `tfsdk:"phone_number_id"`
	ExtensionID   types.String `tfsdk:"extension_id"`
	UsageType     types.String `tfsdk:"usage_type"`
	Type          types.String `tfsdk:"type"`
	AllowReassign types.Bool   `tfsdk:"allow_reassign"`
	PhoneNumber   types.String `tfsdk:"phone_number"`
	TollType      types.String `tfsdk:"toll_type"`
	Status        types.String `tfsdk:"status"`
}

func (r *phoneNumberAssignmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_phone_number_assignment"
}

func (r *phoneNumberAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc, PlanModifiers: useState}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Assigns a phone number that the account already owns to an extension, as a direct number " +
			"or as the number of a phone line.\n\n" +
			"This resource never orders, ports or deletes a number. Creating it takes a number from the account's " +
			"inventory, or a company number, and assigns it to the extension. A number that is assigned to another " +
			"extension, or the main company number, is only moved when `allow_reassign = true`. Changing " +
			"`extension_id` moves the number to the other extension.\n\n" +
			"Destroying this resource only removes it from state: the number stays assigned to the extension. " +
			"RingCentral's assignment call cannot put a number back into the inventory. Unassign it in the RingCentral " +
			"admin portal if that is what you want.\n\n" +
			"Reading uses RingCentral's phone number list, which is in the slowest rate limit group, so refreshing " +
			"many of these resources takes time.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Same as `phone_number_id`.",
				PlanModifiers:       useState,
			},
			"phone_number_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Internal identifier of the phone number, as listed by the " +
					"`ringcentral_phone_numbers` data source.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"extension_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the extension that gets the number.",
			},
			"usage_type": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("DirectNumber"),
				MarkdownDescription: "How the extension uses the number: `DirectNumber`, the default, or `PhoneLine` " +
					"for the number of a digital line.",
				Validators: []validator.String{stringvalidator.OneOf("DirectNumber", "PhoneLine")},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Number type: `VoiceFax`, `VoiceOnly` or `FaxOnly`. Left as it is when not set.",
				PlanModifiers:       useState,
				Validators:          []validator.String{stringvalidator.OneOf("VoiceFax", "VoiceOnly", "FaxOnly")},
			},
			"allow_reassign": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				MarkdownDescription: "Whether creating this resource may take the number away from another extension or " +
					"turn the main company number into an extension number. When `false`, creating it fails in those cases.",
			},
			"phone_number": computed("The number in E.164 format."),
			"toll_type":    computed("`Toll` or `TollFree`."),
			"status":       computed("Number status, for example `Normal` or `Pending`."),
		},
	}
}

var (
	phoneNumberWrite = access{"EditAccounts", "EditCompanyPhoneNumbers"}
	phoneNumberRead  = access{"ReadAccounts", "ReadCompanyPhoneNumbers"}
)

const phoneNumbersPath = client.AccountV2 + "/phone-numbers"

// find looks the number up in the account list, narrowed to one E.164 number when that is known.
func (r *phoneNumberAssignmentResource) find(ctx context.Context, id, number string) (*client.PhoneNumber, error) {
	target := phoneNumbersPath
	if number != "" {
		target = client.WithQuery(target, url.Values{"phoneNumber": {number}})
	}
	numbers, err := client.List[client.PhoneNumber](ctx, r.client, target, client.GroupHeavy, 1000)
	if err != nil {
		return nil, err
	}
	for i := range numbers {
		if string(numbers[i].ID) == id {
			return &numbers[i], nil
		}
	}
	if number != "" {
		return r.find(ctx, id, "")
	}
	return nil, nil
}

func (m *phoneNumberAssignmentModel) fromAPI(api *client.PhoneNumber, pick func(string, types.String) types.String) {
	owner := ""
	if api.Extension != nil {
		owner = string(api.Extension.ID)
	}
	m.ExtensionID = pick(owner, m.ExtensionID)
	m.UsageType = pick(api.UsageType, m.UsageType)
	m.Type = pick(api.Type, m.Type)
	m.PhoneNumber = pick(api.PhoneNumber, m.PhoneNumber)
	m.TollType = pick(api.TollType, m.TollType)
	m.Status = pick(api.Status, m.Status)
}

func (m *phoneNumberAssignmentModel) matches(api *client.PhoneNumber) bool {
	return api.Extension != nil && string(api.Extension.ID) == m.ExtensionID.ValueString() &&
		api.UsageType == m.UsageType.ValueString() && (!known(m.Type) || api.Type == m.Type.ValueString())
}

func (r *phoneNumberAssignmentResource) assign(ctx context.Context, m *phoneNumberAssignmentModel, sendType bool) (*client.PhoneNumber, error) {
	body := client.PhoneNumberAssignment{
		UsageType: m.UsageType.ValueString(),
		Extension: &client.Ref{ID: client.ID(m.ExtensionID.ValueString())},
	}
	if sendType && known(m.Type) {
		body.Type = m.Type.ValueString()
	}
	var out client.PhoneNumber
	err := r.client.Patch(ctx, phoneNumbersPath+"/"+m.PhoneNumberID.ValueString(), client.GroupMedium, body, &out)
	return &out, err
}

func (r *phoneNumberAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.PhoneNumberID.ValueString()
	current, err := r.find(ctx, id, "")
	if err != nil {
		addAPIError(&resp.Diagnostics, "look up the RingCentral phone number", err, phoneNumberRead)
		return
	}
	if current == nil {
		resp.Diagnostics.AddAttributeError(path.Root("phone_number_id"), "RingCentral phone number not found",
			"The account does not own a phone number with the id "+id+". This resource assigns numbers the account "+
				"already has and never orders one.")
		return
	}
	if !m.AllowReassign.ValueBool() {
		switch {
		case current.Extension != nil && string(current.Extension.ID) != m.ExtensionID.ValueString():
			resp.Diagnostics.AddError("Phone number is assigned to another extension",
				current.PhoneNumber+" is assigned to extension "+string(current.Extension.ID)+" now. Set allow_reassign = true "+
					"to move it to extension "+m.ExtensionID.ValueString()+".")
			return
		case current.UsageType == "MainCompanyNumber":
			resp.Diagnostics.AddError("Phone number is the main company number",
				current.PhoneNumber+" is the main company number. Set allow_reassign = true to turn it into an extension number.")
			return
		}
	}
	if !m.matches(current) {
		if current, err = r.assign(ctx, &m, true); err != nil {
			addAPIError(&resp.Diagnostics, "assign the RingCentral phone number", err, phoneNumberWrite)
			return
		}
	}
	m.ID = m.PhoneNumberID
	m.fromAPI(current, plannedValue)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *phoneNumberAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.find(ctx, m.ID.ValueString(), m.PhoneNumber.ValueString())
	if err != nil {
		addAPIError(&resp.Diagnostics, "read the RingCentral phone number", err, phoneNumberRead)
		return
	}
	if current == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	m.PhoneNumberID = m.ID
	m.fromAPI(current, apiValue)
	m.AllowReassign = types.BoolValue(boolOr(m.AllowReassign, false))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *phoneNumberAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current := &client.PhoneNumber{}
	typeChanged := changed(m.Type, state.Type)
	if typeChanged || !m.ExtensionID.Equal(state.ExtensionID) || !m.UsageType.Equal(state.UsageType) {
		var err error
		if current, err = r.assign(ctx, &m, typeChanged); err != nil {
			addAPIError(&resp.Diagnostics, "reassign the RingCentral phone number", err, phoneNumberWrite)
			return
		}
	}
	m.ID = state.ID
	m.fromAPI(current, plannedValue)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *phoneNumberAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m phoneNumberAssignmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	resp.Diagnostics.AddWarning("Phone number left assigned",
		"RingCentral's assignment call cannot return a number to the inventory. The resource was removed from state and "+
			m.PhoneNumber.ValueString()+" stays assigned to extension "+m.ExtensionID.ValueString()+".")
}

func (r *phoneNumberAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

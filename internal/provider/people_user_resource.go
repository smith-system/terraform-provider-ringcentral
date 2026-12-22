package provider

import (
	"context"
	"net/url"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &userResource{}
	_ resource.ResourceWithImportState = &userResource{}
)

func init() {
	extraResources = append(extraResources,
		newUserResource, newExtensionRolesResource, newCallerIDResource, newPhoneNumberAssignmentResource)
}

type userResource struct{ resourceBase }

func newUserResource() resource.Resource { return &userResource{} }

type userModel struct {
	ID               types.String `tfsdk:"id"`
	FirstName        types.String `tfsdk:"first_name"`
	LastName         types.String `tfsdk:"last_name"`
	Email            types.String `tfsdk:"email"`
	ExtensionNumber  types.String `tfsdk:"extension_number"`
	SiteID           types.String `tfsdk:"site_id"`
	JobTitle         types.String `tfsdk:"job_title"`
	Department       types.String `tfsdk:"department"`
	MobilePhone      types.String `tfsdk:"mobile_phone"`
	Status           types.String `tfsdk:"status"`
	Name             types.String `tfsdk:"name"`
	AllowDelete      types.Bool   `tfsdk:"allow_delete"`
	KeepPhoneNumbers types.Bool   `tfsdk:"keep_phone_numbers"`
	KeepPhoneLines   types.Bool   `tfsdk:"keep_phone_lines"`
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	required := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, MarkdownDescription: desc}
	}
	setting := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: desc, PlanModifiers: useState}
	}
	guard := func(def bool, desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(def), MarkdownDescription: desc}
	}
	status := setting("`Enabled`, `Disabled` or `NotActivated`. RingCentral picks the status of a new user when this is " +
		"left out. A disabled user cannot sign in or take calls and keeps their licence.")
	status.Validators = []validator.String{stringvalidator.OneOf("Enabled", "Disabled", "NotActivated")}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Creates and manages a user extension.\n\n" +
			"Creating a user needs a free licence on the account. RingCentral decides whether one is available and " +
			"refuses the request when there is none.\n\n" +
			"Destroy is guarded, because deleting a user frees a paid licence and loses the user's voicemail. With " +
			"`allow_delete = false`, the default, destroying this resource sets the user's status to `Disabled`, removes " +
			"the user from state and reports a warning. The user, the licence and the voicemail stay. With " +
			"`allow_delete = true` destroying this resource deletes the user. Set `allow_delete` and apply before you " +
			"destroy, since the value in state is the one that counts.\n\n" +
			"`ringcentral_extension` is the adopt-only alternative: it manages the same settings of a user that already " +
			"exists and never creates or deletes one. Manage a given user with only one of the two.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the user's extension.",
				PlanModifiers:       useState,
			},
			"first_name":       required("First name of the user."),
			"last_name":        required("Last name of the user."),
			"email":            required("Contact email of the user. RingCentral sends the welcome email to this address."),
			"extension_number": setting("Short extension number. RingCentral picks one when left out."),
			"site_id":          setting("Identifier of the site the user belongs to, on multi-site accounts."),
			"job_title":        setting("Job title. Left as it is when not set."),
			"department":       setting("Department. Left as it is when not set."),
			"mobile_phone":     setting("Mobile number in E.164 format. Left as it is when not set."),
			"status":           status,
			"name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Display name of the user."},
			"allow_delete": guard(false, "Whether destroying this resource deletes the user. When `false`, destroy only "+
				"disables the user and removes it from state."),
			"keep_phone_numbers": guard(true, "Used when the user is deleted. When `true`, the user's direct numbers stay "+
				"on the account as company numbers. When `false`, they are removed from the account."),
			"keep_phone_lines": guard(false, "Used when the user is deleted. When `false`, which is what RingCentral does "+
				"by default, the user's digital lines are deleted, each with its device and phone number. When `true`, "+
				"every digital line is kept as an unassigned extension."),
		},
	}
}

var userLicence = access{"EditAccounts", "AddRemoveUsers"}

func userPath(id string) string { return client.Account + "/extension/" + id }

func apiValue(api string, _ types.String) types.String { return strOrNull(api) }

// plannedValue keeps what was planned and takes the API value only where the plan left it open.
func plannedValue(api string, plan types.String) types.String {
	if known(plan) {
		return plan
	}
	return strOrNull(api)
}

// settings returns the attributes this resource shares with ringcentral_extension.
func (m *userModel) settings() *extensionModel {
	return &extensionModel{
		ExtensionNumber: m.ExtensionNumber, Status: m.Status, FirstName: m.FirstName, LastName: m.LastName, Email: m.Email,
		JobTitle: m.JobTitle, Department: m.Department, MobilePhone: m.MobilePhone, SiteID: m.SiteID,
	}
}

// fromAPI fills the model; pick decides what happens when the API leaves a value out.
func (m *userModel) fromAPI(api *client.Extension, pick func(string, types.String) types.String) {
	c := api.Contact
	if c == nil {
		c = &client.Contact{}
	}
	site := ""
	if api.Site != nil {
		site = string(api.Site.ID)
	}
	m.FirstName = pick(c.FirstName, m.FirstName)
	m.LastName = pick(c.LastName, m.LastName)
	m.Email = pick(c.Email, m.Email)
	m.JobTitle = pick(c.JobTitle, m.JobTitle)
	m.Department = pick(c.Department, m.Department)
	m.MobilePhone = pick(c.MobilePhone, m.MobilePhone)
	m.ExtensionNumber = pick(api.ExtensionNumber, m.ExtensionNumber)
	m.Status = pick(api.Status, m.Status)
	m.SiteID = pick(site, m.SiteID)
	m.Name = strOrNull(api.Name)
}

func boolOr(v types.Bool, fallback bool) bool {
	if !known(v) {
		return fallback
	}
	return v.ValueBool()
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, _ := m.settings().diffBody(&extensionModel{})
	body.Type = "User"
	var created client.Extension
	if err := r.client.Post(ctx, client.Account+"/extension", client.GroupMedium, body, &created); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral user", err, userLicence)
		return
	}
	if created.ID == "" {
		resp.Diagnostics.AddError("Unable to find the new RingCentral user",
			"RingCentral accepted the request but did not return the id of the new user. Find the user in the admin "+
				"portal and import it by extension id.")
		return
	}
	m.ID = types.StringValue(string(created.ID))
	m.fromAPI(&created, plannedValue)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importing := m.FirstName.IsNull()
	var out client.Extension
	if err := r.client.Get(ctx, userPath(m.ID.ValueString()), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral user", err, extensionRead)
		return
	}
	if importing && out.Type != "" && out.Type != "User" {
		resp.Diagnostics.AddError("Not a user extension",
			"Extension "+m.ID.ValueString()+" has the type "+out.Type+". ringcentral_user manages extensions of type User only.")
		return
	}
	m.fromAPI(&out, apiValue)
	m.AllowDelete = types.BoolValue(boolOr(m.AllowDelete, false))
	m.KeepPhoneNumbers = types.BoolValue(boolOr(m.KeepPhoneNumbers, true))
	m.KeepPhoneLines = types.BoolValue(boolOr(m.KeepPhoneLines, false))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	target := userPath(state.ID.ValueString())
	m.ID = state.ID
	var out client.Extension
	if body, touched := m.settings().diffBody(state.settings()); touched {
		if err := r.client.Put(ctx, target, client.GroupMedium, body, &out); err != nil {
			addAPIError(&resp.Diagnostics, "update the RingCentral user", err, extensionWrite)
			return
		}
	} else if err := r.client.Get(ctx, target, client.GroupLight, &out); err != nil {
		addAPIError(&resp.Diagnostics, "read the RingCentral user", err, extensionRead)
		return
	}
	m.fromAPI(&out, plannedValue)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	target := userPath(m.ID.ValueString())
	if !boolOr(m.AllowDelete, false) {
		err := r.client.Put(ctx, target, client.GroupMedium, client.Extension{Status: "Disabled"}, nil)
		if client.IsNotFound(err) {
			return
		}
		if err != nil {
			addAPIError(&resp.Diagnostics, "disable the RingCentral user", err, extensionWrite)
			return
		}
		resp.Diagnostics.AddWarning("User disabled, not deleted",
			"allow_delete is false, so user "+m.ID.ValueString()+" was set to Disabled and removed from state. The user, "+
				"the licence and the voicemail are still there. To delete the user, import it again, set allow_delete = true, "+
				"apply and then destroy, or delete it in the RingCentral admin portal.")
		return
	}
	query := url.Values{
		"savePhoneNumbers": {strconv.FormatBool(boolOr(m.KeepPhoneNumbers, true))},
		"savePhoneLines":   {strconv.FormatBool(boolOr(m.KeepPhoneLines, false))},
	}
	err := r.client.Delete(ctx, client.WithQuery(target, query), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral user", err, userLicence)
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

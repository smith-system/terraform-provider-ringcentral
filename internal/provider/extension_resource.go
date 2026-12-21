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
	_ resource.ResourceWithConfigure   = &extensionResource{}
	_ resource.ResourceWithImportState = &extensionResource{}
)

type extensionResource struct{ resourceBase }

func newExtensionResource() resource.Resource { return &extensionResource{} }

type extensionModel struct {
	ID              types.String `tfsdk:"id"`
	ExtensionNumber types.String `tfsdk:"extension_number"`
	Status          types.String `tfsdk:"status"`
	FirstName       types.String `tfsdk:"first_name"`
	LastName        types.String `tfsdk:"last_name"`
	Email           types.String `tfsdk:"email"`
	JobTitle        types.String `tfsdk:"job_title"`
	Department      types.String `tfsdk:"department"`
	MobilePhone     types.String `tfsdk:"mobile_phone"`
	SiteID          types.String `tfsdk:"site_id"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
}

func (r *extensionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension"
}

func (r *extensionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	useState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	setting := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: desc, PlanModifiers: useState}
	}
	status := setting("`Enabled` or `Disabled`. A disabled user cannot sign in or take calls and keeps their licence.")
	status.Validators = []validator.String{stringvalidator.OneOf("Enabled", "Disabled")}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the settings of an extension that already exists, usually a user.\n\n" +
			"This resource never creates or deletes an extension. Creating a user takes a licence and deleting one " +
			"frees a paid licence and loses the user's voicemail, so both stay in the RingCentral admin portal. " +
			"Creating this resource adopts the extension named by `id` and applies the attributes that are set; " +
			"destroying it only removes it from state. Attributes that are not set are left as they are.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Internal identifier of the existing extension.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"extension_number": setting("Short extension number."),
			"status":           status,
			"first_name":       setting("Contact first name. For non-user extensions this is the extension name."),
			"last_name":        setting("Contact last name, for user extensions."),
			"email":            setting("Contact email."),
			"job_title":        setting("Contact job title."),
			"department":       setting("Contact department."),
			"mobile_phone":     setting("Contact mobile number in E.164 format."),
			"site_id":          setting("Identifier of the site the extension belongs to."),
			"name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Display name of the extension."},
			"type":             schema.StringAttribute{Computed: true, MarkdownDescription: "Extension type, for example `User`.", PlanModifiers: useState},
		},
	}
}

var (
	extensionWrite = access{"EditExtensions", "EditUserInfo"}
	extensionRead  = access{"ReadAccounts", "ReadExtensions"}
)

func changed(plan, state types.String) bool {
	return known(plan) && !plan.Equal(state)
}

// diffBody builds an update holding only the attributes whose planned value differs from state.
func (m *extensionModel) diffBody(state *extensionModel) (client.Extension, bool) {
	body := client.Extension{}
	contact := client.Contact{}
	touched, contactTouched := false, false
	set := func(plan, prior types.String, target *string, isContact bool) {
		if changed(plan, prior) {
			*target = plan.ValueString()
			touched = true
			contactTouched = contactTouched || isContact
		}
	}
	set(m.ExtensionNumber, state.ExtensionNumber, &body.ExtensionNumber, false)
	set(m.Status, state.Status, &body.Status, false)
	set(m.FirstName, state.FirstName, &contact.FirstName, true)
	set(m.LastName, state.LastName, &contact.LastName, true)
	set(m.Email, state.Email, &contact.Email, true)
	set(m.JobTitle, state.JobTitle, &contact.JobTitle, true)
	set(m.Department, state.Department, &contact.Department, true)
	set(m.MobilePhone, state.MobilePhone, &contact.MobilePhone, true)
	if contactTouched {
		body.Contact = &contact
	}
	if changed(m.SiteID, state.SiteID) {
		body.Site = &client.Named{ID: client.ID(m.SiteID.ValueString())}
		touched = true
	}
	return body, touched
}

func (m *extensionModel) fromAPI(api *client.Extension) {
	m.ExtensionNumber = strOrNull(api.ExtensionNumber)
	m.Status = strOrNull(api.Status)
	m.Name = strOrNull(api.Name)
	m.Type = strOrNull(api.Type)
	c := api.Contact
	if c == nil {
		c = &client.Contact{}
	}
	m.FirstName = strOrNull(c.FirstName)
	m.LastName = strOrNull(c.LastName)
	m.Email = strOrNull(c.Email)
	m.JobTitle = strOrNull(c.JobTitle)
	m.Department = strOrNull(c.Department)
	m.MobilePhone = strOrNull(c.MobilePhone)
	m.SiteID = types.StringNull()
	if api.Site != nil {
		m.SiteID = idOrNull(api.Site.ID)
	}
}

func (r *extensionResource) apply(ctx context.Context, m, prior *extensionModel) (found bool, need access, err error) {
	target := client.Account + "/extension/" + m.ID.ValueString()
	var current client.Extension
	if prior == nil {
		if err := r.client.Get(ctx, target, client.GroupLight, &current); err != nil {
			return !client.IsNotFound(err), extensionRead, err
		}
		prior = &extensionModel{}
		prior.fromAPI(&current)
	}
	if body, touched := m.diffBody(prior); touched {
		if err := r.client.Put(ctx, target, client.GroupMedium, body, nil); err != nil {
			return true, extensionWrite, err
		}
	}
	if err := r.client.Get(ctx, target, client.GroupLight, &current); err != nil {
		return true, extensionRead, err
	}
	m.fromAPI(&current)
	return true, extensionRead, nil
}

func (r *extensionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m extensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, need, err := r.apply(ctx, &m, nil)
	if !found {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "RingCentral extension not found",
			"No extension has the id "+m.ID.ValueString()+". This resource manages extensions that already exist and does not create them.")
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "adopt the RingCentral extension", err, need)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m extensionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.Extension
	if err := r.client.Get(ctx, client.Account+"/extension/"+m.ID.ValueString(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral extension", err, extensionRead)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state extensionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, need, err := r.apply(ctx, &m, &state); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral extension", err, need)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *extensionResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Extension left in place",
		"This resource never deletes an extension. It was removed from state and the extension was left as it is. "+
			"Delete the extension in the RingCentral admin portal if that is what you want.")
}

func (r *extensionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &siteResource{}
	_ resource.ResourceWithImportState = &siteResource{}
	_ resource.ResourceWithModifyPlan  = &siteResource{}
)

type siteResource struct{ resourceBase }

func newSiteResource() resource.Resource { return &siteResource{} }

type siteAddressModel struct {
	Street  types.String `tfsdk:"street"`
	City    types.String `tfsdk:"city"`
	State   types.String `tfsdk:"state"`
	Zip     types.String `tfsdk:"zip"`
	Country types.String `tfsdk:"country"`
}

type siteIVRModel struct {
	TopMenuID types.String `tfsdk:"top_menu_id"`
}

type siteModel struct {
	ID                  types.String      `tfsdk:"id"`
	Name                types.String      `tfsdk:"name"`
	ExtensionNumber     types.String      `tfsdk:"extension_number"`
	CallerIDName        types.String      `tfsdk:"caller_id_name"`
	Email               types.String      `tfsdk:"email"`
	Code                types.String      `tfsdk:"code"`
	OperatorExtensionID types.String      `tfsdk:"operator_extension_id"`
	BusinessAddress     *siteAddressModel `tfsdk:"business_address"`
	HomeCountryID       types.String      `tfsdk:"home_country_id"`
	TimezoneID          types.String      `tfsdk:"timezone_id"`
	LanguageID          types.String      `tfsdk:"language_id"`
	GreetingLanguageID  types.String      `tfsdk:"greeting_language_id"`
	FormattingLocaleID  types.String      `tfsdk:"formatting_locale_id"`
	TimeFormat          types.String      `tfsdk:"time_format"`
	IVR                 *siteIVRModel     `tfsdk:"ivr"`
}

func (r *siteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_site"
}

func (r *siteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	defaulted := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, MarkdownDescription: description, PlanModifiers: structureUseState()}
	}
	text := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, MarkdownDescription: description}
	}
	callerID := defaulted("Caller ID name of the site: at most 15 letters, digits and commas.")
	callerID.Validators = []validator.String{stringvalidator.LengthAtMost(15)}
	timeFormat := defaulted("Time format of the site: `12h` or `24h`.")
	timeFormat.Validators = []validator.String{stringvalidator.OneOf("12h", "24h")}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a site of a multi-site account: its name, extension number, address, regional " +
			"settings and, optionally, the top IVR menu of the site.\n\n" +
			"Destroying this resource deletes the site in RingCentral. The RingCentral API documentation does not say " +
			"what happens to the users, queues and numbers that belong to a deleted site, so move them to another site " +
			"before you destroy this resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the site, which is also its extension id.",
				PlanModifiers:       structureUseState(),
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the site.",
			},
			"extension_number": defaulted("Extension number of the site. RingCentral picks one when left out."),
			"caller_id_name":   callerID,
			"email":            defaulted("Contact email of the site."),
			"code": defaulted("Site code, the prefix of the extension numbers of the site. RingCentral accepts it only " +
				"when the site is created, so a later change is refused at plan time."),
			"operator_extension_id": defaulted("Extension id of the operator, who receives the faxes and text messages of " +
				"the site. Needs multi-level IVR on the account."),
			"business_address": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "Business address of the site. Left alone when the block is not set, in which case " +
					"RingCentral uses the company address.",
				Attributes: map[string]schema.Attribute{
					"street":  text("Street address."),
					"city":    text("City."),
					"state":   text("State or province. RingCentral requires it for the USA, the UK and Canada."),
					"zip":     text("Postal code."),
					"country": text("Country name, for example `United States`."),
				},
			},
			"home_country_id":      defaulted("Identifier of the home country of the site. Defaults to the company setting."),
			"timezone_id":          defaulted("Identifier of the time zone of the site. Defaults to the company setting."),
			"language_id":          defaulted("Identifier of the user interface language of the site. Defaults to the company setting."),
			"greeting_language_id": defaulted("Identifier of the language of the telephony greetings of the site. Defaults to the company setting."),
			"formatting_locale_id": defaulted("Identifier of the locale used to format numbers and dates. Defaults to the company setting."),
			"time_format":          timeFormat,
			"ivr": schema.SingleNestedAttribute{
				Optional: true,
				MarkdownDescription: "IVR settings of the site. Left alone when the block is not set. Only the top menu is " +
					"managed: the key actions of the site IVR (star, hash, no input) are never sent by this resource.",
				Attributes: map[string]schema.Attribute{
					"top_menu_id": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Identifier of the IVR menu that answers the calls of the site.",
					},
				},
			},
		},
	}
}

var (
	siteCreate = access{"EditAccounts", "Sites"}
	siteUpdate = access{"EditExtensions", "Sites"}
	siteRead   = access{"ReadAccounts", "ReadExtensions"}
)

func sitePath(id string) string { return client.Account + "/sites/" + id }

func (r *siteResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("code"), &plan)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("code"), &state)...)
	if known(plan) && !plan.Equal(state) {
		resp.Diagnostics.AddAttributeError(path.Root("code"), "Site code cannot be changed",
			"The RingCentral API accepts a site code only when the site is created. Change the code in the admin portal, "+
				"or keep the current value "+state.String()+" in the configuration.")
	}
}

func (m *siteModel) body(create bool) client.SiteDetail {
	body := client.SiteDetail{
		Name:            m.Name.ValueString(),
		ExtensionNumber: m.ExtensionNumber.ValueString(),
		CallerIDName:    m.CallerIDName.ValueString(),
		Email:           m.Email.ValueString(),
		Operator:        refOrNil(m.OperatorExtensionID),
	}
	if create {
		body.Code = m.Code.ValueString()
	}
	if a := m.BusinessAddress; a != nil {
		body.BusinessAddress = &client.Address{
			Street: a.Street.ValueString(), City: a.City.ValueString(), State: a.State.ValueString(),
			Zip: a.Zip.ValueString(), Country: a.Country.ValueString(),
		}
	}
	regional := client.SiteRegionalSettings{
		HomeCountry:      refOrNil(m.HomeCountryID),
		Timezone:         refOrNil(m.TimezoneID),
		Language:         refOrNil(m.LanguageID),
		GreetingLanguage: refOrNil(m.GreetingLanguageID),
		FormattingLocale: refOrNil(m.FormattingLocaleID),
		TimeFormat:       m.TimeFormat.ValueString(),
	}
	if regional != (client.SiteRegionalSettings{}) {
		body.RegionalSettings = &regional
	}
	return body
}

func (m *siteModel) fromAPI(api *client.SiteDetail, importing bool) {
	m.ID = keepStr(string(api.ID), m.ID)
	m.Name = keepStr(api.Name, m.Name)
	m.ExtensionNumber = keepStr(api.ExtensionNumber, m.ExtensionNumber)
	m.CallerIDName = keepStr(api.CallerIDName, m.CallerIDName)
	m.Email = keepStr(api.Email, m.Email)
	m.Code = keepStr(api.Code, m.Code)
	m.OperatorExtensionID = keepStr(structureRefID(api.Operator), m.OperatorExtensionID)
	regional := api.RegionalSettings
	if regional == nil {
		regional = &client.SiteRegionalSettings{}
	}
	m.HomeCountryID = keepStr(structureRefID(regional.HomeCountry), m.HomeCountryID)
	m.TimezoneID = keepStr(structureRefID(regional.Timezone), m.TimezoneID)
	m.LanguageID = keepStr(structureRefID(regional.Language), m.LanguageID)
	m.GreetingLanguageID = keepStr(structureRefID(regional.GreetingLanguage), m.GreetingLanguageID)
	m.FormattingLocaleID = keepStr(structureRefID(regional.FormattingLocale), m.FormattingLocaleID)
	m.TimeFormat = keepStr(regional.TimeFormat, m.TimeFormat)

	address := api.BusinessAddress
	if importing && address != nil && m.BusinessAddress == nil {
		m.BusinessAddress = &siteAddressModel{}
	}
	if a := m.BusinessAddress; a != nil {
		if address == nil {
			address = &client.Address{}
		}
		a.Street = structurePick(address.Street, a.Street, importing)
		a.City = structurePick(address.City, a.City, importing)
		a.State = structurePick(address.State, a.State, importing)
		a.Zip = structurePick(address.Zip, a.Zip, importing)
		a.Country = structurePick(address.Country, a.Country, importing)
	}
}

func (r *siteResource) writeIVR(ctx context.Context, m *siteModel, diags *diag.Diagnostics) {
	if m.IVR == nil {
		return
	}
	body := client.SiteIVRSettings{TopMenu: refOrNil(m.IVR.TopMenuID)}
	var out client.SiteIVRSettings
	if err := r.client.Put(ctx, sitePath(m.ID.ValueString())+"/ivr", client.GroupMedium, body, &out); err != nil {
		addAPIError(diags, "set the IVR settings of the RingCentral site", err, siteCreate)
		return
	}
	m.IVR.TopMenuID = keepStr(structureRefID(out.TopMenu), m.IVR.TopMenuID)
}

func (r *siteResource) readIVR(ctx context.Context, m *siteModel, importing bool, diags *diag.Diagnostics) {
	if m.IVR == nil && !importing {
		return
	}
	var out client.SiteIVRSettings
	err := r.client.Get(ctx, sitePath(m.ID.ValueString())+"/ivr", client.GroupMedium, &out)
	switch {
	case err != nil && importing:
		diags.AddWarning("Site IVR settings not imported", "The IVR settings of the site could not be read, so the "+
			"`ivr` block was left out of the imported state: "+err.Error())
	case err != nil:
		addAPIError(diags, "read the IVR settings of the RingCentral site", err, siteRead)
	case out.TopMenu != nil && out.TopMenu.ID != "":
		m.IVR = &siteIVRModel{TopMenuID: types.StringValue(string(out.TopMenu.ID))}
	case m.IVR != nil:
		m.IVR.TopMenuID = types.StringNull()
	}
}

func (r *siteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m siteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.SiteDetail
	if err := r.client.Post(ctx, client.Account+"/sites", client.GroupMedium, m.body(true), &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral site", err, siteCreate)
		return
	}
	m.fromAPI(&out, false)
	r.writeIVR(ctx, &m, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *siteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m siteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importing := m.Name.IsNull()
	var out client.SiteDetail
	if err := r.client.Get(ctx, sitePath(m.ID.ValueString()), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral site", err, siteRead)
		return
	}
	m.fromAPI(&out, importing)
	r.readIVR(ctx, &m, importing, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *siteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m siteModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.SiteDetail
	if err := r.client.Put(ctx, sitePath(m.ID.ValueString()), client.GroupLight, m.body(false), &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral site", err, siteUpdate)
		return
	}
	m.fromAPI(&out, false)
	r.writeIVR(ctx, &m, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *siteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m siteModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, sitePath(m.ID.ValueString()), client.GroupLight)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral site", err, siteCreate)
	}
}

func (r *siteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &emergencyLocationResource{}
	_ resource.ResourceWithImportState = &emergencyLocationResource{}
)

type emergencyLocationResource struct{ resourceBase }

func newEmergencyLocationResource() resource.Resource { return &emergencyLocationResource{} }

type emergencyAddressModel struct {
	Street       types.String `tfsdk:"street"`
	Street2      types.String `tfsdk:"street2"`
	City         types.String `tfsdk:"city"`
	State        types.String `tfsdk:"state"`
	Zip          types.String `tfsdk:"zip"`
	Country      types.String `tfsdk:"country"`
	CustomerName types.String `tfsdk:"customer_name"`
}

type emergencyLocationModel struct {
	ID            types.String           `tfsdk:"id"`
	Name          types.String           `tfsdk:"name"`
	SiteID        types.String           `tfsdk:"site_id"`
	Address       *emergencyAddressModel `tfsdk:"address"`
	AddressStatus types.String           `tfsdk:"address_status"`
	UsageStatus   types.String           `tfsdk:"usage_status"`
}

func (r *emergencyLocationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_emergency_location"
}

func (r *emergencyLocationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	text := func(required bool, description string) schema.StringAttribute {
		return schema.StringAttribute{Required: required, Optional: !required, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a company emergency response location: the address that is passed to the emergency " +
			"services when a phone assigned to the location dials an emergency number.\n\n" +
			"RingCentral validates the address and may take some time to do so. Until then `address_status` reads " +
			"`Provisioning`; check that it becomes `Valid` before you rely on the location. If RingCentral stores the " +
			"address in another form, the next plan shows the difference; a difference in letter case only is ignored.\n\n" +
			"Destroying this resource deletes the location. When RingCentral answers that the deletion is forbidden or " +
			"restricted, for example because the location is still in use, the destroy fails and the location stays " +
			"managed. Only public locations with the default address form are managed; the address forms for Australia " +
			"and France are not.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Internal identifier of the emergency response location.",
				PlanModifiers:       structureUseState(),
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the location.",
			},
			"site_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Identifier of the site the location belongs to, on multi-site accounts.",
				PlanModifiers:       structureUseState(),
			},
			"address": schema.SingleNestedAttribute{
				Required:            true,
				MarkdownDescription: "Address of the location.",
				Attributes: map[string]schema.Attribute{
					"street":        text(true, "First line of the address."),
					"street2":       text(false, "Second line of the address: apartment, suite, unit, building or floor."),
					"city":          text(true, "City."),
					"state":         text(false, "State or province name. RingCentral requires it for the USA, the UK and Canada."),
					"zip":           text(false, "Postal code."),
					"country":       text(true, "Country name."),
					"customer_name": text(false, "Customer name that is registered with the address."),
				},
			},
			"address_status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Result of the address validation: `Valid`, `Invalid` or `Provisioning`.",
			},
			"usage_status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the location is in use: `Active` or `Inactive`.",
			},
		},
	}
}

var emergencyAccess = access{"EditAccounts", "ConfigureEmergencyMaps"}

const emergencyPath = client.Account + "/emergency-locations"

func (m *emergencyLocationModel) body(site types.String) client.EmergencyLocation {
	a := m.Address
	return client.EmergencyLocation{
		Name: m.Name.ValueString(),
		Site: refOrNil(site),
		Address: &client.EmergencyAddress{
			Street: a.Street.ValueString(), Street2: a.Street2.ValueString(), City: a.City.ValueString(),
			State: a.State.ValueString(), Zip: a.Zip.ValueString(), Country: a.Country.ValueString(),
			CustomerName: a.CustomerName.ValueString(),
		},
	}
}

// fromAPI fills the model; the address is only read when refreshing, so that a write keeps the planned text.
func (m *emergencyLocationModel) fromAPI(api *client.EmergencyLocation, readAddress, importing bool) {
	m.ID = keepStr(string(api.ID), m.ID)
	m.Name = keepStr(api.Name, m.Name)
	m.SiteID = keepStr(structureRefID(api.Site), m.SiteID)
	m.AddressStatus = strOrNull(api.AddressStatus)
	m.UsageStatus = strOrNull(api.UsageStatus)
	if !readAddress || api.Address == nil {
		return
	}
	if m.Address == nil {
		m.Address = &emergencyAddressModel{}
	}
	a := m.Address
	a.Street = structureFold(api.Address.Street, a.Street, importing)
	a.Street2 = structureFold(api.Address.Street2, a.Street2, importing)
	a.City = structureFold(api.Address.City, a.City, importing)
	a.State = structureFold(api.Address.State, a.State, importing)
	a.Zip = structureFold(api.Address.Zip, a.Zip, importing)
	a.Country = structureFold(api.Address.Country, a.Country, importing)
	a.CustomerName = structureFold(api.Address.CustomerName, a.CustomerName, importing)
}

func (r *emergencyLocationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m emergencyLocationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.EmergencyLocation
	if err := r.client.Post(ctx, emergencyPath, client.GroupMedium, m.body(m.SiteID), &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral emergency location", err, emergencyAccess)
		return
	}
	m.fromAPI(&out, false, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *emergencyLocationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m emergencyLocationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.EmergencyLocation
	if err := r.client.Get(ctx, emergencyPath+"/"+m.ID.ValueString(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral emergency location", err, emergencyAccess)
		return
	}
	m.fromAPI(&out, true, m.Name.IsNull())
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *emergencyLocationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m emergencyLocationModel
	var site types.String
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("site_id"), &site)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.EmergencyLocation
	body := m.body(structureConfigured(m.SiteID, site))
	if err := r.client.Put(ctx, emergencyPath+"/"+m.ID.ValueString(), client.GroupHeavy, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral emergency location", err, emergencyAccess)
		return
	}
	m.fromAPI(&out, false, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *emergencyLocationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m emergencyLocationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.EmergencyLocationDeletion
	_, err := r.client.Do(ctx, http.MethodDelete, emergencyPath+"/"+m.ID.ValueString(), client.GroupHeavy, nil, &out)
	if err != nil {
		if !client.IsNotFound(err) {
			addAPIError(&resp.Diagnostics, "delete the RingCentral emergency location", err, emergencyAccess)
		}
		return
	}
	refused := map[string]bool{"Forbidden": true, "Restricted": true, "Failed": true}
	reason := out.Deletion
	for _, location := range out.EmergencyLocations {
		if refused[location.Deletion] {
			reason = location.Deletion + " " + location.Errors.ErrorCode + " " + location.Errors.Message
		}
	}
	if refused[out.Deletion] || reason != out.Deletion {
		resp.Diagnostics.AddError("RingCentral did not delete the emergency location",
			"Deleting emergency location "+m.ID.ValueString()+" was answered with: "+reason+". This usually means that "+
				"phones or users are still assigned to the location. Assign them to another location first.")
	}
}

func (r *emergencyLocationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

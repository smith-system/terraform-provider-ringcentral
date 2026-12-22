package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &callerIDResource{}
	_ resource.ResourceWithImportState = &callerIDResource{}
)

type callerIDResource struct{ resourceBase }

func newCallerIDResource() resource.Resource { return &callerIDResource{} }

type callerIDEntry struct {
	Type          types.String `tfsdk:"type"`
	PhoneNumberID types.String `tfsdk:"phone_number_id"`
}

type callerIDModel struct {
	ID                              types.String `tfsdk:"id"`
	ExtensionID                     types.String `tfsdk:"extension_id"`
	ByFeature                       types.Map    `tfsdk:"by_feature"`
	ByDevice                        types.Map    `tfsdk:"by_device"`
	ExtensionNameForOutboundCalls   types.Bool   `tfsdk:"extension_name_for_outbound_calls"`
	ExtensionNumberForInternalCalls types.Bool   `tfsdk:"extension_number_for_internal_calls"`
}

var (
	callerIDEntryType = types.ObjectType{AttrTypes: map[string]attr.Type{"type": types.StringType, "phone_number_id": types.StringType}}
	callerIDFeatures  = []string{"RingOut", "RingMe", "CallFlip", "FaxNumber", "AdditionalSoftphone", "Alternate",
		"CommonPhone", "MobileApp", "Delegated"}
	callerIDWrite = access{"EditExtensions", "EditCallerIDSettings"}
	callerIDRead  = access{"ReadAccounts", "ReadCallerIDSettings"}
)

// ringOutOnly rejects CurrentLocation for every feature other than RingOut.
type ringOutOnly struct{}

func (ringOutOnly) Description(context.Context) string {
	return "CurrentLocation is supported for the RingOut feature only"
}

func (v ringOutOnly) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v ringOutOnly) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !known(req.ConfigValue) || req.ConfigValue.ValueString() != "CurrentLocation" {
		return
	}
	steps := req.Path.Steps()
	if len(steps) > 1 && steps[len(steps)-2].Equal(path.PathStepElementKeyString("RingOut")) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid caller ID type", v.Description(ctx)+".")
}

func (r *callerIDResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_caller_id"
}

func (r *callerIDResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	entry := func(kinds string, validators ...validator.String) schema.NestedAttributeObject {
		return schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What is shown: " + kinds,
				Validators:          validators,
			},
			"phone_number_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Identifier of the phone number to show, for the type `PhoneNumber`. It must be a " +
					"number of the account that the extension may use. The number is not tracked when this is left out.",
			},
		}}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, MarkdownDescription: desc,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the outbound caller ID settings of one extension: which number people see when " +
			"the extension calls out, per telephony feature and per device.\n\n" +
			"Caller ID settings always exist, so there is nothing to create or delete. Creating this resource adopts " +
			"the settings of the extension and applies what is set here. Destroying it only removes it from state and " +
			"leaves the settings as they are. Features, devices and flags that are not set are left as they are and " +
			"are not tracked.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Same as `extension_id`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"extension_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Identifier of the extension.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"by_feature": schema.MapNestedAttribute{
				Optional: true,
				MarkdownDescription: "Caller ID per telephony feature. The key is the feature: `RingOut`, `RingMe`, " +
					"`CallFlip`, `FaxNumber`, `AdditionalSoftphone`, `Alternate`, `CommonPhone`, `MobileApp` or `Delegated`. " +
					"Features that are not listed are left as they are.",
				NestedObject: entry("`PhoneNumber` for a number of the account, `Blocked` to hide the caller ID, or "+
					"`CurrentLocation`, which only the `RingOut` feature supports.",
					stringvalidator.OneOf("PhoneNumber", "Blocked", "CurrentLocation"), ringOutOnly{}),
				Validators: []validator.Map{mapvalidator.KeysAre(stringvalidator.OneOf(callerIDFeatures...))},
			},
			"by_device": schema.MapNestedAttribute{
				Optional: true,
				MarkdownDescription: "Caller ID per device of the extension. The key is the device id. Devices that are " +
					"not listed are left as they are.",
				NestedObject: entry("`PhoneNumber` for a number of the account or `Blocked` to hide the caller ID.",
					stringvalidator.OneOf("PhoneNumber", "Blocked")),
			},
			"extension_name_for_outbound_calls": flag("Whether the user's first and last name are used as the caller " +
				"ID name on outbound calls. Left as it is when not set."),
			"extension_number_for_internal_calls": flag("Whether the extension number is the caller ID on internal " +
				"calls. Left as it is when not set."),
		},
	}
}

func callerIDPath(extensionID string) string {
	return client.Account + "/extension/" + extensionID + "/caller-id"
}

func callerIDEntries(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]callerIDEntry {
	out := map[string]callerIDEntry{}
	if known(m) {
		diags.Append(m.ElementsAs(ctx, &out, false)...)
	}
	return out
}

func (e callerIDEntry) setting() *client.CallerIDSetting {
	s := &client.CallerIDSetting{Type: e.Type.ValueString()}
	if known(e.PhoneNumberID) && e.PhoneNumberID.ValueString() != "" {
		s.PhoneInfo = &client.CallerIDPhone{ID: client.ID(e.PhoneNumberID.ValueString())}
	}
	return s
}

// changedKeys returns, sorted, the keys of plan whose entry is new or differs from prior.
func changedKeys(plan, prior map[string]callerIDEntry) []string {
	keys := []string{}
	for key, entry := range plan {
		if old, ok := prior[key]; !ok || !old.Type.Equal(entry.Type) || !old.PhoneNumberID.Equal(entry.PhoneNumberID) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// body builds an update holding only what differs from prior; a nil prior sends everything that is set.
func (m *callerIDModel) body(ctx context.Context, prior *callerIDModel, diags *diag.Diagnostics) (client.CallerID, bool) {
	if prior == nil {
		prior = &callerIDModel{}
	}
	body := client.CallerID{}
	features := callerIDEntries(ctx, m.ByFeature, diags)
	for _, key := range changedKeys(features, callerIDEntries(ctx, prior.ByFeature, diags)) {
		body.ByFeature = append(body.ByFeature, client.CallerIDByFeature{Feature: key, CallerID: features[key].setting()})
	}
	devices := callerIDEntries(ctx, m.ByDevice, diags)
	for _, key := range changedKeys(devices, callerIDEntries(ctx, prior.ByDevice, diags)) {
		body.ByDevice = append(body.ByDevice, client.CallerIDByDevice{Device: &client.Ref{ID: client.ID(key)}, CallerID: devices[key].setting()})
	}
	if known(m.ExtensionNameForOutboundCalls) && !m.ExtensionNameForOutboundCalls.Equal(prior.ExtensionNameForOutboundCalls) {
		body.ExtensionNameForOutboundCalls = boolPtr(m.ExtensionNameForOutboundCalls)
	}
	if known(m.ExtensionNumberForInternalCalls) && !m.ExtensionNumberForInternalCalls.Equal(prior.ExtensionNumberForInternalCalls) {
		body.ExtensionNumberForInternalCalls = boolPtr(m.ExtensionNumberForInternalCalls)
	}
	touched := len(body.ByFeature)+len(body.ByDevice) > 0 || body.ExtensionNameForOutboundCalls != nil ||
		body.ExtensionNumberForInternalCalls != nil
	return body, touched
}

// fillEntries reads every entry while importing and otherwise only the entries that are managed.
func fillEntries(ctx context.Context, current types.Map, api map[string]*client.CallerIDSetting, importing bool, diags *diag.Diagnostics) types.Map {
	phoneID := func(s *client.CallerIDSetting) string {
		if s.PhoneInfo == nil {
			return ""
		}
		return string(s.PhoneInfo.ID)
	}
	entries := map[string]callerIDEntry{}
	if importing {
		for key, s := range api {
			entries[key] = callerIDEntry{Type: strOrNull(s.Type), PhoneNumberID: strOrNull(phoneID(s))}
		}
	} else {
		for key, entry := range callerIDEntries(ctx, current, diags) {
			if s := api[key]; s != nil {
				entry.Type = keepStr(s.Type, entry.Type)
				if !entry.PhoneNumberID.IsNull() {
					entry.PhoneNumberID = keepStr(phoneID(s), entry.PhoneNumberID)
				}
			}
			entries[key] = entry
		}
	}
	if (importing && len(entries) == 0) || (!importing && !known(current)) {
		return types.MapNull(callerIDEntryType)
	}
	out, d := types.MapValueFrom(ctx, callerIDEntryType, entries)
	diags.Append(d...)
	return out
}

func (m *callerIDModel) fromAPI(ctx context.Context, api *client.CallerID, importing bool, diags *diag.Diagnostics) {
	features := map[string]*client.CallerIDSetting{}
	for _, f := range api.ByFeature {
		if f.CallerID != nil {
			features[f.Feature] = f.CallerID
		}
	}
	devices := map[string]*client.CallerIDSetting{}
	for _, d := range api.ByDevice {
		if d.CallerID != nil && d.Device != nil {
			devices[string(d.Device.ID)] = d.CallerID
		}
	}
	m.ByFeature = fillEntries(ctx, m.ByFeature, features, importing, diags)
	m.ByDevice = fillEntries(ctx, m.ByDevice, devices, importing, diags)
	m.ExtensionNameForOutboundCalls = keepBool(api.ExtensionNameForOutboundCalls, m.ExtensionNameForOutboundCalls)
	m.ExtensionNumberForInternalCalls = keepBool(api.ExtensionNumberForInternalCalls, m.ExtensionNumberForInternalCalls)
}

// apply sends what differs from prior and fills the flags the plan left open.
func (r *callerIDResource) apply(ctx context.Context, m, prior *callerIDModel, diags *diag.Diagnostics) (need access, err error) {
	target := callerIDPath(m.ExtensionID.ValueString())
	body, touched := m.body(ctx, prior, diags)
	if diags.HasError() {
		return callerIDWrite, nil
	}
	var out client.CallerID
	if touched {
		if err := r.client.Put(ctx, target, client.GroupMedium, body, &out); err != nil {
			return callerIDWrite, err
		}
	} else if err := r.client.Get(ctx, target, client.GroupLight, &out); err != nil {
		return callerIDRead, err
	}
	m.ID = m.ExtensionID
	if !known(m.ExtensionNameForOutboundCalls) {
		m.ExtensionNameForOutboundCalls = boolOrNull(out.ExtensionNameForOutboundCalls)
	}
	if !known(m.ExtensionNumberForInternalCalls) {
		m.ExtensionNumberForInternalCalls = boolOrNull(out.ExtensionNumberForInternalCalls)
	}
	return callerIDRead, nil
}

func (r *callerIDResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m callerIDModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	need, err := r.apply(ctx, &m, nil, &resp.Diagnostics)
	if client.IsNotFound(err) {
		resp.Diagnostics.AddAttributeError(path.Root("extension_id"), "RingCentral extension not found",
			"No extension has the id "+m.ExtensionID.ValueString()+".")
		return
	}
	if err != nil {
		addAPIError(&resp.Diagnostics, "set the caller ID of the RingCentral extension", err, need)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callerIDResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m callerIDModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	importing := m.ExtensionID.IsNull()
	var out client.CallerID
	if err := r.client.Get(ctx, callerIDPath(m.ID.ValueString()), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the caller ID of the RingCentral extension", err, callerIDRead)
		return
	}
	m.ExtensionID = m.ID
	m.fromAPI(ctx, &out, importing, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callerIDResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state callerIDModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if need, err := r.apply(ctx, &m, &state, &resp.Diagnostics); err != nil {
		addAPIError(&resp.Diagnostics, "update the caller ID of the RingCentral extension", err, need)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *callerIDResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Caller ID settings left in place",
		"Caller ID settings cannot be deleted in RingCentral. The resource was removed from state and the settings were "+
			"left as they are.")
}

func (r *callerIDResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

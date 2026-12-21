package provider

import (
	"context"
	"strings"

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

type callerModel struct {
	CallerID types.String `tfsdk:"caller_id"`
	Name     types.String `tfsdk:"name"`
}

type ruleFields struct {
	ID                 types.String   `tfsdk:"id"`
	Name               types.String   `tfsdk:"name"`
	Enabled            types.Bool     `tfsdk:"enabled"`
	Callers            []callerModel  `tfsdk:"callers"`
	CalledNumbers      types.Set      `tfsdk:"called_numbers"`
	Schedule           *scheduleModel `tfsdk:"schedule"`
	CallHandlingAction types.String   `tfsdk:"call_handling_action"`
}

type companyRuleModel struct {
	ruleFields
	BypassExtensionID types.String `tfsdk:"bypass_extension_id"`
}

type extensionRuleModel struct {
	ruleFields
	ExtensionID         types.String `tfsdk:"extension_id"`
	TransferExtensionID types.String `tfsdk:"transfer_extension_id"`
	ForwardingNumber    types.String `tfsdk:"forwarding_number"`
	Screening           types.String `tfsdk:"screening"`
}

type ruleModel interface {
	common() *ruleFields
	collection() string
	extraToAPI(api *client.AnsweringRule)
	extraFromAPI(api *client.AnsweringRule, importing bool)
}

func (m *companyRuleModel) common() *ruleFields { return &m.ruleFields }
func (m *companyRuleModel) collection() string  { return client.Account + "/answering-rule" }
func (m *companyRuleModel) extraToAPI(api *client.AnsweringRule) {
	api.Extension = refOrNil(m.BypassExtensionID)
}
func (m *companyRuleModel) extraFromAPI(api *client.AnsweringRule, importing bool) {
	id := ""
	if api.Extension != nil {
		id = string(api.Extension.ID)
	}
	m.BypassExtensionID = managedStr(id, m.BypassExtensionID, importing)
}

func (m *extensionRuleModel) common() *ruleFields { return &m.ruleFields }
func (m *extensionRuleModel) collection() string {
	return client.Account + "/extension/" + m.ExtensionID.ValueString() + "/answering-rule"
}
func (m *extensionRuleModel) extraToAPI(api *client.AnsweringRule) {
	if ref := refOrNil(m.TransferExtensionID); ref != nil {
		api.Transfer = &client.Transfer{Extension: ref}
	}
	if known(m.ForwardingNumber) {
		api.UnconditionalForwarding = &client.UnconditionalForwarding{PhoneNumber: m.ForwardingNumber.ValueString()}
	}
	if known(m.Screening) {
		api.Screening = m.Screening.ValueString()
	}
}
func (m *extensionRuleModel) extraFromAPI(api *client.AnsweringRule, importing bool) {
	transfer, number := "", ""
	if api.Transfer != nil && api.Transfer.Extension != nil {
		transfer = string(api.Transfer.Extension.ID)
	}
	if api.UnconditionalForwarding != nil {
		number = api.UnconditionalForwarding.PhoneNumber
	}
	m.TransferExtensionID = managedStr(transfer, m.TransferExtensionID, importing)
	m.ForwardingNumber = managedStr(number, m.ForwardingNumber, importing)
	m.Screening = keepStr(api.Screening, m.Screening)
}

// managedStr follows the API for attributes that are set or being imported and leaves unset ones null.
func managedStr(api string, prior types.String, importing bool) types.String {
	if !importing && prior.IsNull() {
		return prior
	}
	return strOrNull(api)
}

func ruleToAPI(ctx context.Context, m ruleModel, create bool, resp interface{ AddError(string, string) }) client.AnsweringRule {
	f := m.common()
	callers := make([]client.Caller, 0, len(f.Callers))
	for _, c := range f.Callers {
		callers = append(callers, client.Caller{CallerID: c.CallerID.ValueString(), Name: c.Name.ValueString()})
	}
	called := []client.CalledNumber{}
	if known(f.CalledNumbers) {
		var numbers []string
		if diags := f.CalledNumbers.ElementsAs(ctx, &numbers, false); diags.HasError() {
			resp.AddError("Invalid called_numbers", "called_numbers must be a set of strings.")
		}
		for _, n := range numbers {
			called = append(called, client.CalledNumber{PhoneNumber: n})
		}
	}
	schedule := scheduleToAPI(f.Schedule)
	if schedule == nil {
		schedule = &client.Schedule{}
	}
	api := client.AnsweringRule{
		Type:               "Custom",
		Name:               f.Name.ValueString(),
		Enabled:            boolPtr(f.Enabled),
		Callers:            &callers,
		CalledNumbers:      &called,
		Schedule:           schedule,
		CallHandlingAction: f.CallHandlingAction.ValueString(),
	}
	if create {
		if len(callers) == 0 {
			api.Callers = nil
		}
		if len(called) == 0 {
			api.CalledNumbers = nil
		}
		if f.Schedule == nil {
			api.Schedule = nil
		}
	}
	m.extraToAPI(&api)
	return api
}

func ruleFromAPI(m ruleModel, api *client.AnsweringRule) {
	f := m.common()
	importing := f.Name.IsNull()
	f.ID = idOrNull(api.ID)
	f.Name = keepStr(api.Name, f.Name)
	f.Enabled = keepBool(api.Enabled, f.Enabled)
	f.CallHandlingAction = keepStr(api.CallHandlingAction, f.CallHandlingAction)
	if importing || f.Schedule != nil {
		f.Schedule = scheduleFromAPI(api.Schedule, f.Schedule)
	}

	var apiCallers []client.Caller
	if api.Callers != nil {
		apiCallers = *api.Callers
	}
	if (importing && len(apiCallers) > 0) || f.Callers != nil {
		callers := make([]callerModel, 0, len(apiCallers))
		for _, c := range apiCallers {
			callers = append(callers, callerModel{CallerID: strOrNull(c.CallerID), Name: strOrNull(c.Name)})
		}
		f.Callers = callers
	}

	numbers := []string{}
	if api.CalledNumbers != nil {
		for _, n := range *api.CalledNumbers {
			numbers = append(numbers, n.PhoneNumber)
		}
	}
	if (importing && len(numbers) > 0) || known(f.CalledNumbers) {
		f.CalledNumbers = stringSet(numbers)
	} else {
		f.CalledNumbers = types.SetNull(types.StringType)
	}
	m.extraFromAPI(api, importing)
}

func ruleCommonAttributes(actions []string, actionDesc string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Internal identifier of the rule.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Name of the rule, at most 30 characters.",
			Validators:          []validator.String{stringvalidator.LengthBetween(1, 30)},
		},
		"enabled": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(true),
			MarkdownDescription: "Whether the rule is active. Defaults to `true`.",
		},
		"callers": schema.SetNestedAttribute{
			Optional:            true,
			MarkdownDescription: "Apply the rule to calls from these callers.",
			NestedObject: schema.NestedAttributeObject{
				Attributes: map[string]schema.Attribute{
					"caller_id": schema.StringAttribute{Required: true, MarkdownDescription: "Phone number of the caller."},
					"name":      schema.StringAttribute{Optional: true, MarkdownDescription: "Display name of the caller."},
				},
			},
		},
		"called_numbers": schema.SetAttribute{
			Optional:            true,
			ElementType:         types.StringType,
			MarkdownDescription: "Apply the rule to calls to these numbers of the account, in E.164 format.",
		},
		"schedule": scheduleAttribute(),
		"call_handling_action": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: actionDesc,
			Validators:          []validator.String{stringvalidator.OneOf(actions...)},
		},
	}
}

type ruleResource[T any, PT interface {
	*T
	ruleModel
}] struct {
	resourceBase
	typeName string
	schema   schema.Schema
	read     access
	write    access
	importer func(ctx context.Context, id string, resp *resource.ImportStateResponse)
}

func (r *ruleResource[T, PT]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.typeName
}

func (r *ruleResource[T, PT]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

func (r *ruleResource[T, PT]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := ruleToAPI(ctx, m, true, &resp.Diagnostics)
	var out client.AnsweringRule
	if err := r.client.Post(ctx, m.collection(), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral answering rule", err, r.write)
		return
	}
	ruleFromAPI(m, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.AnsweringRule
	if err := r.client.Get(ctx, m.collection()+"/"+m.common().ID.ValueString(), client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral answering rule", err, r.read)
		return
	}
	ruleFromAPI(m, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := ruleToAPI(ctx, m, false, &resp.Diagnostics)
	var out client.AnsweringRule
	if err := r.client.Put(ctx, m.collection()+"/"+m.common().ID.ValueString(), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral answering rule", err, r.write)
		return
	}
	ruleFromAPI(m, &out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Delete(ctx, m.collection()+"/"+m.common().ID.ValueString(), client.GroupMedium)
	if err != nil && !client.IsNotFound(err) {
		addAPIError(&resp.Diagnostics, "delete the RingCentral answering rule", err, r.write)
	}
}

func (r *ruleResource[T, PT]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	r.importer(ctx, req.ID, resp)
}

func newCompanyAnsweringRuleResource() resource.Resource {
	attrs := ruleCommonAttributes([]string{"Operator", "Disconnect", "Bypass"},
		"What happens to matching calls: `Operator` plays the company greeting and offers the operator, "+
			"`Disconnect` plays the greeting and hangs up, `Bypass` skips the greeting and connects to `bypass_extension_id`.")
	attrs["bypass_extension_id"] = schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "Extension that calls go to when `call_handling_action` is `Bypass`.",
	}
	return &ruleResource[companyRuleModel, *companyRuleModel]{
		typeName: "_company_answering_rule",
		schema: schema.Schema{
			MarkdownDescription: "Manages a custom company answering rule (call handling rule), which decides how calls to " +
				"company numbers are handled for given callers, dialled numbers or times, for example on a holiday.",
			Attributes: attrs,
		},
		read:  access{"ReadAccounts", "ReadCompanyAnsweringRules"},
		write: access{"EditAccounts", "EditCompanyAnsweringRules"},
		importer: func(ctx context.Context, id string, resp *resource.ImportStateResponse) {
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		},
	}
}

func newAnsweringRuleResource() resource.Resource {
	attrs := ruleCommonAttributes(
		[]string{"ForwardCalls", "UnconditionalForwarding", "TransferToExtension", "TakeMessagesOnly", "PlayAnnouncementOnly"},
		"What happens to matching calls: `ForwardCalls` rings the extension's forwarding numbers, `UnconditionalForwarding` "+
			"sends the call to `forwarding_number`, `TransferToExtension` sends it to `transfer_extension_id`, "+
			"`TakeMessagesOnly` goes straight to voicemail and `PlayAnnouncementOnly` plays the announcement and hangs up.")
	attrs["extension_id"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Identifier of the extension the rule belongs to.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	attrs["transfer_extension_id"] = schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "Extension that calls go to when `call_handling_action` is `TransferToExtension`.",
	}
	attrs["forwarding_number"] = schema.StringAttribute{
		Optional:            true,
		MarkdownDescription: "Phone number that calls go to when `call_handling_action` is `UnconditionalForwarding`.",
	}
	attrs["screening"] = schema.StringAttribute{
		Optional:            true,
		Computed:            true,
		MarkdownDescription: "Call screening: `Off`, `NoCallerId`, `UnknownCallerId` or `Always`.",
		Validators:          []validator.String{stringvalidator.OneOf("Off", "NoCallerId", "UnknownCallerId", "Always")},
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
	return &ruleResource[extensionRuleModel, *extensionRuleModel]{
		typeName: "_answering_rule",
		schema: schema.Schema{
			MarkdownDescription: "Manages a custom answering rule (call handling rule) of one extension. The built-in " +
				"business hours and after hours rules, and the forwarding and queue settings inside a rule, are not managed.",
			Attributes: attrs,
		},
		read:  access{"ReadAccounts", "ReadUserAnsweringRules"},
		write: access{"EditExtensions", "EditUserAnsweringRules"},
		importer: func(ctx context.Context, id string, resp *resource.ImportStateResponse) {
			ext, rule, ok := strings.Cut(id, "/")
			if !ok || ext == "" || rule == "" {
				resp.Diagnostics.AddError("Invalid import id", "Use the form <extension_id>/<rule_id>.")
				return
			}
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("extension_id"), ext)...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), rule)...)
		},
	}
}

package provider

import (
	"context"
	"maps"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	companyHandlingFields
}

type extensionRuleModel struct {
	ruleFields
	ExtensionID types.String `tfsdk:"extension_id"`
	handlingFields
}

// ruleModel is one kind of answering rule: custom or built-in, of the company or of an extension.
type ruleModel interface {
	collection() string
	ruleID() string
	toAPI(ctx context.Context, create bool, diags *diag.Diagnostics) client.AnsweringRule
	fromAPI(api *client.AnsweringRule)
}

func (f *ruleFields) ruleID() string { return f.ID.ValueString() }

func (m *companyRuleModel) collection() string { return client.Account + "/answering-rule" }
func (m *companyRuleModel) toAPI(ctx context.Context, create bool, diags *diag.Diagnostics) client.AnsweringRule {
	api := m.customToAPI(ctx, create, diags)
	m.companyHandlingFields.toAPI(&api)
	return api
}
func (m *companyRuleModel) fromAPI(api *client.AnsweringRule) {
	m.companyHandlingFields.fromAPI(api, m.customFromAPI(api))
}

func (m *extensionRuleModel) collection() string {
	return client.Account + "/extension/" + m.ExtensionID.ValueString() + "/answering-rule"
}
func (m *extensionRuleModel) toAPI(ctx context.Context, create bool, diags *diag.Diagnostics) client.AnsweringRule {
	api := m.customToAPI(ctx, create, diags)
	m.handlingFields.toAPI(ctx, &api, create, diags)
	return api
}
func (m *extensionRuleModel) fromAPI(api *client.AnsweringRule) {
	m.handlingFields.fromAPI(api, m.customFromAPI(api))
}

// managedStr follows the API for attributes that are set or being imported and leaves unset ones null.
func managedStr(api string, prior types.String, importing bool) types.String {
	if !importing && prior.IsNull() {
		return prior
	}
	return strOrNull(api)
}

func (f *ruleFields) customToAPI(ctx context.Context, create bool, diags *diag.Diagnostics) client.AnsweringRule {
	callers := make([]client.Caller, 0, len(f.Callers))
	for _, c := range f.Callers {
		callers = append(callers, client.Caller{CallerID: c.CallerID.ValueString(), Name: c.Name.ValueString()})
	}
	called := []client.CalledNumber{}
	if known(f.CalledNumbers) {
		var numbers []string
		if f.CalledNumbers.ElementsAs(ctx, &numbers, false).HasError() {
			diags.AddError("Invalid called_numbers", "called_numbers must be a set of strings.")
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
	return api
}

// customFromAPI reports whether the rule is being imported, which is when its required name is not in state yet.
func (f *ruleFields) customFromAPI(api *client.AnsweringRule) bool {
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
	return importing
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
	query    string
	builtin  bool
	importer func(ctx context.Context, id string, resp *resource.ImportStateResponse)
}

func (r *ruleResource[T, PT]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.typeName
}

func (r *ruleResource[T, PT]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

func rulePath(m ruleModel) string { return m.collection() + "/" + m.ruleID() }

func (r *ruleResource[T, PT]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.toAPI(ctx, !r.builtin, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.AnsweringRule
	if r.builtin {
		if err := r.client.Put(ctx, rulePath(m), client.GroupMedium, body, &out); err != nil {
			addAPIError(&resp.Diagnostics, "update the built-in RingCentral answering rule", err, r.write)
			return
		}
	} else if err := r.client.Post(ctx, m.collection(), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "create the RingCentral answering rule", err, r.write)
		return
	}
	m.fromAPI(&out)
	if !r.builtin && body.Forwarding != nil {
		var full client.AnsweringRule
		if err := r.client.Get(ctx, rulePath(m)+r.query, client.GroupLight, &full); err != nil {
			addAPIError(&resp.Diagnostics, "read the RingCentral answering rule", err, r.read)
		} else {
			m.fromAPI(&full)
		}
	}
	planned := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, planned)...)
	keepPlanned(planned, m)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.AnsweringRule
	if err := r.client.Get(ctx, rulePath(m)+r.query, client.GroupLight, &out); err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addAPIError(&resp.Diagnostics, "read the RingCentral answering rule", err, r.read)
		return
	}
	m.fromAPI(&out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.toAPI(ctx, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	var out client.AnsweringRule
	if err := r.client.Put(ctx, rulePath(m), client.GroupMedium, body, &out); err != nil {
		addAPIError(&resp.Diagnostics, "update the RingCentral answering rule", err, r.write)
		return
	}
	m.fromAPI(&out)
	planned := PT(new(T))
	resp.Diagnostics.Append(req.Plan.Get(ctx, planned)...)
	keepPlanned(planned, m)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *ruleResource[T, PT]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	m := PT(new(T))
	resp.Diagnostics.Append(req.State.Get(ctx, m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.builtin {
		resp.Diagnostics.AddWarning("Built-in RingCentral answering rule left in place",
			"RingCentral has no call to delete the built-in rule "+m.ruleID()+". It was removed from the state only and "+
				"keeps the settings it has now.")
		return
	}
	err := r.client.Delete(ctx, rulePath(m), client.GroupMedium)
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
	maps.Copy(attrs, companyHandlingAttributes())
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
	attrs := ruleCommonAttributes(extensionRuleActions, "What happens to matching calls: "+extensionRuleActionsDesc)
	maps.Copy(attrs, handlingAttributes())
	attrs["extension_id"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Identifier of the extension the rule belongs to.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	return &ruleResource[extensionRuleModel, *extensionRuleModel]{
		typeName: "_answering_rule",
		schema: schema.Schema{
			MarkdownDescription: "Manages a custom answering rule (call handling rule) of one extension, including the " +
				"queue, forwarding, voicemail and greeting settings inside it. The built-in business hours and after hours " +
				"rules are managed with `ringcentral_default_answering_rule`.",
			Attributes: attrs,
		},
		read:  access{"ReadAccounts", "ReadUserAnsweringRules"},
		write: access{"EditExtensions", "EditUserAnsweringRules"},
		query: showInactiveNumbers,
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

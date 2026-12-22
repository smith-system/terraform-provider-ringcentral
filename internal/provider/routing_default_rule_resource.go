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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

func init() {
	extraResources = append(extraResources, newDefaultAnsweringRuleResource, newCompanyDefaultAnsweringRuleResource,
		newCallQueueOverflowResource, newForwardingNumberResource)
}

var builtinRuleNames = []string{"business-hours-rule", "after-hours-rule"}

func isBuiltinRule(name string) bool {
	return name == builtinRuleNames[0] || name == builtinRuleNames[1]
}

type defaultRuleModel struct {
	ID                 types.String `tfsdk:"id"`
	ExtensionID        types.String `tfsdk:"extension_id"`
	Rule               types.String `tfsdk:"rule"`
	CallHandlingAction types.String `tfsdk:"call_handling_action"`
	handlingFields
}

type companyDefaultRuleModel struct {
	ID                 types.String `tfsdk:"id"`
	Rule               types.String `tfsdk:"rule"`
	CallHandlingAction types.String `tfsdk:"call_handling_action"`
	companyHandlingFields
}

// key returns the extension and rule name, taken from the import id while the attributes are not in state yet.
func (m *defaultRuleModel) key() (extension, rule string) {
	if m.Rule.IsNull() {
		extension, rule, _ = strings.Cut(m.ID.ValueString(), "/")
		return extension, rule
	}
	return m.ExtensionID.ValueString(), m.Rule.ValueString()
}

func (m *defaultRuleModel) collection() string {
	extension, _ := m.key()
	return client.Account + "/extension/" + extension + "/answering-rule"
}

func (m *defaultRuleModel) ruleID() string {
	_, rule := m.key()
	return rule
}

func (m *defaultRuleModel) toAPI(ctx context.Context, _ bool, diags *diag.Diagnostics) client.AnsweringRule {
	api := client.AnsweringRule{CallHandlingAction: m.CallHandlingAction.ValueString()}
	m.handlingFields.toAPI(ctx, &api, false, diags)
	return api
}

func (m *defaultRuleModel) fromAPI(api *client.AnsweringRule) {
	importing := m.Rule.IsNull()
	extension, rule := m.key()
	m.ID = types.StringValue(extension + "/" + rule)
	m.ExtensionID, m.Rule = types.StringValue(extension), types.StringValue(rule)
	m.CallHandlingAction = keepStr(api.CallHandlingAction, m.CallHandlingAction)
	m.handlingFields.fromAPI(api, importing)
}

func (m *companyDefaultRuleModel) collection() string { return client.Account + "/answering-rule" }

func (m *companyDefaultRuleModel) ruleID() string {
	if m.Rule.IsNull() {
		return m.ID.ValueString()
	}
	return m.Rule.ValueString()
}

func (m *companyDefaultRuleModel) toAPI(_ context.Context, _ bool, _ *diag.Diagnostics) client.AnsweringRule {
	api := client.AnsweringRule{CallHandlingAction: m.CallHandlingAction.ValueString()}
	m.companyHandlingFields.toAPI(&api)
	return api
}

func (m *companyDefaultRuleModel) fromAPI(api *client.AnsweringRule) {
	importing := m.Rule.IsNull()
	rule := m.ruleID()
	m.ID, m.Rule = types.StringValue(rule), types.StringValue(rule)
	m.CallHandlingAction = keepStr(api.CallHandlingAction, m.CallHandlingAction)
	m.companyHandlingFields.fromAPI(api, importing)
}

func defaultRuleAttributes(idDesc, ruleDesc, actionDesc string, actions []string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: idDesc,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"rule": schema.StringAttribute{
			Required:            true,
			MarkdownDescription: ruleDesc,
			Validators:          []validator.String{stringvalidator.OneOf(builtinRuleNames...)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"call_handling_action": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: actionDesc,
			Validators:          []validator.String{stringvalidator.OneOf(actions...)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
	}
}

const builtinRuleLifecycle = "\n\nThe rule always exists and RingCentral has no call to create or delete it. Creating this " +
	"resource adopts the rule and applies the configured settings to it. Destroying this resource only removes the rule " +
	"from the state: the rule keeps the settings it has at that moment."

func newDefaultAnsweringRuleResource() resource.Resource {
	attrs := defaultRuleAttributes(
		"Identifier of the resource in the form `<extension_id>/<rule>`.",
		"Which built-in rule to manage: `business-hours-rule` for calls during the extension's business hours, or "+
			"`after-hours-rule` for calls outside them. The after hours rule is only in effect when business hours are set.",
		"What happens to calls: "+extensionRuleActionsDesc+" The current action is kept when left out.",
		extensionRuleActions)
	maps.Copy(attrs, handlingAttributes())
	attrs["extension_id"] = schema.StringAttribute{
		Required:            true,
		MarkdownDescription: "Identifier of the extension the rule belongs to, for example a user or a call queue.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
	return &ruleResource[defaultRuleModel, *defaultRuleModel]{
		typeName: "_default_answering_rule",
		schema: schema.Schema{
			MarkdownDescription: "Manages one of the two built-in answering rules (call handling rules) of an extension: " +
				"how its calls are handled during business hours or after hours. For a call queue this is where ring " +
				"order, hold time and what happens to waiting callers are set, for a user where call forwarding is set." +
				builtinRuleLifecycle,
			Attributes: attrs,
		},
		read:    access{"ReadAccounts", "ReadUserAnsweringRules"},
		write:   access{"EditExtensions", "EditUserAnsweringRules"},
		query:   showInactiveNumbers,
		builtin: true,
		importer: func(ctx context.Context, id string, resp *resource.ImportStateResponse) {
			extension, rule, _ := strings.Cut(id, "/")
			if extension == "" || !isBuiltinRule(rule) {
				resp.Diagnostics.AddError("Invalid import id",
					"Use the form <extension_id>/<rule>, where rule is business-hours-rule or after-hours-rule.")
				return
			}
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		},
	}
}

func newCompanyDefaultAnsweringRuleResource() resource.Resource {
	attrs := defaultRuleAttributes(
		"Identifier of the resource, which is the rule name.",
		"Which built-in rule to manage: `business-hours-rule` for calls during the company business hours, or "+
			"`after-hours-rule` for calls outside them. The after hours rule is only in effect when business hours are set.",
		"What happens to calls to company numbers: `Operator` plays the company greeting and offers the operator, "+
			"`Disconnect` plays the greeting and hangs up, `Bypass` skips the greeting and connects to "+
			"`bypass_extension_id`. The current action is kept when left out.",
		[]string{"Operator", "Disconnect", "Bypass"})
	maps.Copy(attrs, companyHandlingAttributes())
	return &ruleResource[companyDefaultRuleModel, *companyDefaultRuleModel]{
		typeName: "_company_default_answering_rule",
		schema: schema.Schema{
			MarkdownDescription: "Manages one of the two built-in company answering rules (call handling rules): how " +
				"calls to company numbers are handled during business hours or after hours." + builtinRuleLifecycle,
			Attributes: attrs,
		},
		read:    access{"ReadAccounts", "ReadCompanyAnsweringRules"},
		write:   access{"EditAccounts", "EditCompanyAnsweringRules"},
		builtin: true,
		importer: func(ctx context.Context, id string, resp *resource.ImportStateResponse) {
			if !isBuiltinRule(id) {
				resp.Diagnostics.AddError("Invalid import id", "Use business-hours-rule or after-hours-rule.")
				return
			}
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		},
	}
}

package provider

import (
	"context"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/smith-system/terraform-provider-ringcentral/internal/client"
)

var extensionRuleActions = []string{
	"ForwardCalls", "UnconditionalForwarding", "AgentQueue", "TransferToExtension", "TakeMessagesOnly",
	"PlayAnnouncementOnly", "SharedLines",
}

const extensionRuleActionsDesc = "`ForwardCalls` rings the extension's apps and forwarding numbers as set in `forwarding`, " +
	"`UnconditionalForwarding` sends the call to `forwarding_number`, `AgentQueue` distributes the call to the members of a " +
	"call queue as set in `queue`, `TransferToExtension` sends it to `transfer_extension_id`, `TakeMessagesOnly` goes " +
	"straight to voicemail, `PlayAnnouncementOnly` plays the announcement and hangs up and `SharedLines` rings the phones " +
	"of a shared line group."

// showInactiveNumbers makes rule reads include forwarding ring groups that are turned off.
const showInactiveNumbers = "?showInactiveNumbers=true"

var ruleQueueEvents = []string{"HoldTimeExpiration", "MaxCallers", "NoAnswer"}

type ruleQueueTransferModel struct {
	ExtensionID types.String `tfsdk:"extension_id"`
	Action      types.String `tfsdk:"action"`
}

type ruleQueueForwardModel struct {
	PhoneNumber types.String `tfsdk:"phone_number"`
	Action      types.String `tfsdk:"action"`
}

type ruleQueueModel struct {
	TransferMode                types.String             `tfsdk:"transfer_mode"`
	AgentTimeout                types.Int64              `tfsdk:"agent_timeout"`
	WrapUpTime                  types.Int64              `tfsdk:"wrap_up_time"`
	HoldTime                    types.Int64              `tfsdk:"hold_time"`
	MaxCallers                  types.Int64              `tfsdk:"max_callers"`
	MaxCallersAction            types.String             `tfsdk:"max_callers_action"`
	HoldTimeExpirationAction    types.String             `tfsdk:"hold_time_expiration_action"`
	NoAnswerAction              types.String             `tfsdk:"no_answer_action"`
	HoldAudioInterruptionMode   types.String             `tfsdk:"hold_audio_interruption_mode"`
	HoldAudioInterruptionPeriod types.Int64              `tfsdk:"hold_audio_interruption_period"`
	Transfer                    []ruleQueueTransferModel `tfsdk:"transfer"`
	UnconditionalForwarding     []ruleQueueForwardModel  `tfsdk:"unconditional_forwarding"`
	FixedOrderAgentIDs          types.List               `tfsdk:"fixed_order_agent_ids"`
}

type ruleForwardingGroupModel struct {
	Index               types.Int64 `tfsdk:"index"`
	RingCount           types.Int64 `tfsdk:"ring_count"`
	Enabled             types.Bool  `tfsdk:"enabled"`
	ForwardingNumberIDs types.Set   `tfsdk:"forwarding_number_ids"`
}

type ruleForwardingModel struct {
	NotifyMySoftPhones    types.Bool                 `tfsdk:"notify_my_soft_phones"`
	SoftPhonesRingCount   types.Int64                `tfsdk:"soft_phones_ring_count"`
	SoftPhonesAlwaysRing  types.Bool                 `tfsdk:"soft_phones_always_ring"`
	SoftPhonesPositionTop types.Bool                 `tfsdk:"soft_phones_position_top"`
	RingingMode           types.String               `tfsdk:"ringing_mode"`
	Rules                 []ruleForwardingGroupModel `tfsdk:"rules"`
}

type ruleVoicemailModel struct {
	Enabled              types.Bool   `tfsdk:"enabled"`
	RecipientExtensionID types.String `tfsdk:"recipient_extension_id"`
}

type ruleGreetingModel struct {
	Type     types.String `tfsdk:"type"`
	PresetID types.String `tfsdk:"preset_id"`
	CustomID types.String `tfsdk:"custom_id"`
}

// handlingFields are the call handling settings shared by custom and built-in extension rules.
type handlingFields struct {
	TransferExtensionID types.String         `tfsdk:"transfer_extension_id"`
	ForwardingNumber    types.String         `tfsdk:"forwarding_number"`
	Screening           types.String         `tfsdk:"screening"`
	Queue               *ruleQueueModel      `tfsdk:"queue"`
	Forwarding          *ruleForwardingModel `tfsdk:"forwarding"`
	Voicemail           *ruleVoicemailModel  `tfsdk:"voicemail"`
	Greetings           []ruleGreetingModel  `tfsdk:"greetings"`
}

// companyHandlingFields are the call handling settings shared by custom and built-in company rules.
type companyHandlingFields struct {
	BypassExtensionID types.String        `tfsdk:"bypass_extension_id"`
	Greetings         []ruleGreetingModel `tfsdk:"greetings"`
}

func ruleRefID(ref *client.Ref) string {
	if ref == nil {
		return ""
	}
	return string(ref.ID)
}

func (h *handlingFields) toAPI(ctx context.Context, api *client.AnsweringRule, create bool, diags *diag.Diagnostics) {
	if ref := refOrNil(h.TransferExtensionID); ref != nil {
		api.Transfer = &client.Transfer{Extension: ref}
	}
	if known(h.ForwardingNumber) {
		api.UnconditionalForwarding = &client.UnconditionalForwarding{PhoneNumber: h.ForwardingNumber.ValueString()}
	}
	if known(h.Screening) {
		api.Screening = h.Screening.ValueString()
	}
	api.Queue = ruleQueueToAPI(ctx, h.Queue, diags)
	api.Forwarding = ruleForwardingToAPI(h.Forwarding)
	if api.Forwarding != nil && !create {
		show := true
		api.ShowInactiveNumbers = &show
	}
	api.Voicemail = ruleVoicemailToAPI(h.Voicemail)
	api.Greetings = ruleGreetingsToAPI(h.Greetings)
}

func (h *handlingFields) fromAPI(api *client.AnsweringRule, importing bool) {
	number := ""
	if api.UnconditionalForwarding != nil {
		number = api.UnconditionalForwarding.PhoneNumber
	}
	transfer := ""
	if api.Transfer != nil {
		transfer = ruleRefID(api.Transfer.Extension)
	}
	h.TransferExtensionID = managedStr(transfer, h.TransferExtensionID, importing)
	h.ForwardingNumber = managedStr(number, h.ForwardingNumber, importing)
	h.Screening = keepStr(api.Screening, h.Screening)
	h.Queue = ruleQueueFromAPI(api.Queue, h.Queue, importing)
	h.Forwarding = ruleForwardingFromAPI(api.Forwarding, h.Forwarding, importing)
	h.Voicemail = ruleVoicemailFromAPI(api.Voicemail, h.Voicemail, importing)
	h.Greetings = ruleGreetingsFromAPI(api.Greetings, h.Greetings, importing)
}

func (h *companyHandlingFields) toAPI(api *client.AnsweringRule) {
	api.Extension = refOrNil(h.BypassExtensionID)
	api.Greetings = ruleGreetingsToAPI(h.Greetings)
}

func (h *companyHandlingFields) fromAPI(api *client.AnsweringRule, importing bool) {
	h.BypassExtensionID = managedStr(ruleRefID(api.Extension), h.BypassExtensionID, importing)
	h.Greetings = ruleGreetingsFromAPI(api.Greetings, h.Greetings, importing)
}

func ruleQueueToAPI(ctx context.Context, m *ruleQueueModel, diags *diag.Diagnostics) *client.RuleQueue {
	if m == nil {
		return nil
	}
	q := &client.RuleQueue{
		TransferMode:                m.TransferMode.ValueString(),
		AgentTimeout:                intPtr(m.AgentTimeout),
		WrapUpTime:                  intPtr(m.WrapUpTime),
		HoldTime:                    intPtr(m.HoldTime),
		MaxCallers:                  intPtr(m.MaxCallers),
		MaxCallersAction:            m.MaxCallersAction.ValueString(),
		HoldTimeExpirationAction:    m.HoldTimeExpirationAction.ValueString(),
		NoAnswerAction:              m.NoAnswerAction.ValueString(),
		HoldAudioInterruptionMode:   m.HoldAudioInterruptionMode.ValueString(),
		HoldAudioInterruptionPeriod: intPtr(m.HoldAudioInterruptionPeriod),
	}
	if m.Transfer != nil {
		list := make([]client.RuleQueueTransfer, 0, len(m.Transfer))
		for _, t := range m.Transfer {
			list = append(list, client.RuleQueueTransfer{Extension: refOrNil(t.ExtensionID), Action: t.Action.ValueString()})
		}
		q.Transfer = &list
	}
	if m.UnconditionalForwarding != nil {
		list := make([]client.UnconditionalForwarding, 0, len(m.UnconditionalForwarding))
		for _, f := range m.UnconditionalForwarding {
			list = append(list, client.UnconditionalForwarding{PhoneNumber: f.PhoneNumber.ValueString(), Action: f.Action.ValueString()})
		}
		q.UnconditionalForwarding = &list
	}
	if known(m.FixedOrderAgentIDs) {
		var ids []string
		diags.Append(m.FixedOrderAgentIDs.ElementsAs(ctx, &ids, false)...)
		agents := make([]client.FixedOrderAgent, 0, len(ids))
		for i, id := range ids {
			agents = append(agents, client.FixedOrderAgent{Extension: &client.Ref{ID: client.ID(id)}, Index: int64(i + 1)})
		}
		q.FixedOrderAgents = &agents
	}
	return q
}

func ruleQueueFromAPI(api *client.RuleQueue, prior *ruleQueueModel, importing bool) *ruleQueueModel {
	if prior == nil {
		if !importing || api == nil {
			return nil
		}
		prior = &ruleQueueModel{FixedOrderAgentIDs: types.ListNull(types.StringType)}
	}
	if api == nil {
		api = &client.RuleQueue{}
	}
	out := &ruleQueueModel{
		TransferMode:                keepStr(api.TransferMode, prior.TransferMode),
		AgentTimeout:                keepInt(api.AgentTimeout, prior.AgentTimeout),
		WrapUpTime:                  keepInt(api.WrapUpTime, prior.WrapUpTime),
		HoldTime:                    keepInt(api.HoldTime, prior.HoldTime),
		MaxCallers:                  keepInt(api.MaxCallers, prior.MaxCallers),
		MaxCallersAction:            keepStr(api.MaxCallersAction, prior.MaxCallersAction),
		HoldTimeExpirationAction:    keepStr(api.HoldTimeExpirationAction, prior.HoldTimeExpirationAction),
		NoAnswerAction:              keepStr(api.NoAnswerAction, prior.NoAnswerAction),
		HoldAudioInterruptionMode:   keepStr(api.HoldAudioInterruptionMode, prior.HoldAudioInterruptionMode),
		HoldAudioInterruptionPeriod: keepInt(api.HoldAudioInterruptionPeriod, prior.HoldAudioInterruptionPeriod),
		Transfer:                    prior.Transfer,
		UnconditionalForwarding:     prior.UnconditionalForwarding,
		FixedOrderAgentIDs:          prior.FixedOrderAgentIDs,
	}
	if api.Transfer != nil && (prior.Transfer != nil || (importing && len(*api.Transfer) > 0)) {
		out.Transfer = make([]ruleQueueTransferModel, 0, len(*api.Transfer))
		for _, t := range *api.Transfer {
			out.Transfer = append(out.Transfer, ruleQueueTransferModel{ExtensionID: strOrNull(ruleRefID(t.Extension)), Action: strOrNull(t.Action)})
		}
	}
	if api.UnconditionalForwarding != nil && (prior.UnconditionalForwarding != nil || (importing && len(*api.UnconditionalForwarding) > 0)) {
		out.UnconditionalForwarding = make([]ruleQueueForwardModel, 0, len(*api.UnconditionalForwarding))
		for _, f := range *api.UnconditionalForwarding {
			out.UnconditionalForwarding = append(out.UnconditionalForwarding,
				ruleQueueForwardModel{PhoneNumber: strOrNull(f.PhoneNumber), Action: strOrNull(f.Action)})
		}
	}
	if api.FixedOrderAgents != nil && (known(prior.FixedOrderAgentIDs) || (importing && len(*api.FixedOrderAgents) > 0)) {
		agents := append([]client.FixedOrderAgent(nil), *api.FixedOrderAgents...)
		sort.SliceStable(agents, func(i, j int) bool { return agents[i].Index < agents[j].Index })
		ids := make([]attr.Value, 0, len(agents))
		for _, a := range agents {
			ids = append(ids, types.StringValue(ruleRefID(a.Extension)))
		}
		out.FixedOrderAgentIDs = types.ListValueMust(types.StringType, ids)
	}
	return out
}

func ruleForwardingToAPI(m *ruleForwardingModel) *client.RuleForwarding {
	if m == nil {
		return nil
	}
	f := &client.RuleForwarding{
		NotifyMySoftPhones:    boolPtr(m.NotifyMySoftPhones),
		SoftPhonesRingCount:   intPtr(m.SoftPhonesRingCount),
		SoftPhonesAlwaysRing:  boolPtr(m.SoftPhonesAlwaysRing),
		SoftPhonesPositionTop: boolPtr(m.SoftPhonesPositionTop),
		RingingMode:           m.RingingMode.ValueString(),
	}
	if m.Rules != nil {
		rules := make([]client.ForwardingRule, 0, len(m.Rules))
		for _, r := range m.Rules {
			numbers := []client.Ref{}
			for _, id := range sortedSetStrings(r.ForwardingNumberIDs) {
				numbers = append(numbers, client.Ref{ID: client.ID(id)})
			}
			rules = append(rules, client.ForwardingRule{
				Index: intPtr(r.Index), RingCount: intPtr(r.RingCount), Enabled: boolPtr(r.Enabled), ForwardingNumbers: numbers,
			})
		}
		f.Rules = &rules
	}
	return f
}

func ruleForwardingFromAPI(api *client.RuleForwarding, prior *ruleForwardingModel, importing bool) *ruleForwardingModel {
	if prior == nil {
		if !importing || api == nil {
			return nil
		}
		prior = &ruleForwardingModel{}
	}
	if api == nil {
		api = &client.RuleForwarding{}
	}
	out := &ruleForwardingModel{
		NotifyMySoftPhones:    keepBool(api.NotifyMySoftPhones, prior.NotifyMySoftPhones),
		SoftPhonesRingCount:   keepInt(api.SoftPhonesRingCount, prior.SoftPhonesRingCount),
		SoftPhonesAlwaysRing:  keepBool(api.SoftPhonesAlwaysRing, prior.SoftPhonesAlwaysRing),
		SoftPhonesPositionTop: prior.SoftPhonesPositionTop,
		RingingMode:           keepStr(api.RingingMode, prior.RingingMode),
	}
	if importing || !prior.SoftPhonesPositionTop.IsNull() {
		out.SoftPhonesPositionTop = keepBool(api.SoftPhonesPositionTop, prior.SoftPhonesPositionTop)
	}
	switch {
	case api.Rules == nil && prior.Rules != nil:
		out.Rules = make([]ruleForwardingGroupModel, 0, len(prior.Rules))
		for _, p := range prior.Rules {
			out.Rules = append(out.Rules, ruleForwardingGroupFromAPI(client.ForwardingRule{}, p))
		}
	case api.Rules != nil && (prior.Rules != nil || importing):
		out.Rules = ruleForwardingGroupsFromAPI(*api.Rules, prior.Rules)
		if prior.Rules == nil && len(out.Rules) == 0 {
			out.Rules = nil
		}
	}
	return out
}

func sortedSetStrings(set types.Set) []string {
	out := []string{}
	for _, e := range set.Elements() {
		if s, ok := e.(types.String); ok {
			out = append(out, s.ValueString())
		}
	}
	sort.Strings(out)
	return out
}

func ruleForwardingGroupKey(r client.ForwardingRule) string {
	ids := make([]string, 0, len(r.ForwardingNumbers))
	for _, n := range r.ForwardingNumbers {
		ids = append(ids, string(n.ID))
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// ruleForwardingGroupsFromAPI keeps the configured order, matches groups by their numbers and skips unused inactive ones.
func ruleForwardingGroupsFromAPI(api []client.ForwardingRule, prior []ruleForwardingGroupModel) []ruleForwardingGroupModel {
	byKey := make(map[string]int, len(api))
	for i, r := range api {
		byKey[ruleForwardingGroupKey(r)] = i
	}
	used := make([]bool, len(api))
	out := make([]ruleForwardingGroupModel, 0, len(api))
	for _, p := range prior {
		i, ok := byKey[strings.Join(sortedSetStrings(p.ForwardingNumberIDs), ",")]
		switch {
		case ok && !used[i]:
			used[i] = true
			out = append(out, ruleForwardingGroupFromAPI(api[i], p))
		case known(p.Enabled) && !p.Enabled.ValueBool():
			out = append(out, ruleForwardingGroupFromAPI(client.ForwardingRule{}, p))
		}
	}
	rest := []client.ForwardingRule{}
	for i, r := range api {
		if !used[i] && (r.Enabled == nil || *r.Enabled) {
			rest = append(rest, r)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		a, b := rest[i].Index, rest[j].Index
		return a != nil && (b == nil || *a < *b)
	})
	for _, r := range rest {
		out = append(out, ruleForwardingGroupFromAPI(r, ruleForwardingGroupModel{}))
	}
	return out
}

func ruleForwardingGroupFromAPI(api client.ForwardingRule, prior ruleForwardingGroupModel) ruleForwardingGroupModel {
	out := ruleForwardingGroupModel{
		Index:               keepInt(api.Index, prior.Index),
		RingCount:           keepInt(api.RingCount, prior.RingCount),
		Enabled:             keepBool(api.Enabled, prior.Enabled),
		ForwardingNumberIDs: prior.ForwardingNumberIDs,
	}
	if api.ForwardingNumbers != nil || !known(prior.ForwardingNumberIDs) {
		ids := make([]string, 0, len(api.ForwardingNumbers))
		for _, n := range api.ForwardingNumbers {
			ids = append(ids, string(n.ID))
		}
		out.ForwardingNumberIDs = stringSet(ids)
	}
	return out
}

func ruleVoicemailToAPI(m *ruleVoicemailModel) *client.RuleVoicemail {
	if m == nil {
		return nil
	}
	return &client.RuleVoicemail{Enabled: boolPtr(m.Enabled), Recipient: refOrNil(m.RecipientExtensionID)}
}

func ruleVoicemailFromAPI(api *client.RuleVoicemail, prior *ruleVoicemailModel, importing bool) *ruleVoicemailModel {
	if prior == nil {
		if !importing || api == nil {
			return nil
		}
		prior = &ruleVoicemailModel{}
	}
	if api == nil {
		api = &client.RuleVoicemail{}
	}
	return &ruleVoicemailModel{
		Enabled:              keepBool(api.Enabled, prior.Enabled),
		RecipientExtensionID: keepStr(ruleRefID(api.Recipient), prior.RecipientExtensionID),
	}
}

func ruleGreetingsToAPI(m []ruleGreetingModel) []client.RuleGreeting {
	if len(m) == 0 {
		return nil
	}
	out := make([]client.RuleGreeting, 0, len(m))
	for _, g := range m {
		out = append(out, client.RuleGreeting{Type: g.Type.ValueString(), Preset: refOrNil(g.PresetID), Custom: refOrNil(g.CustomID)})
	}
	return out
}

// ruleGreetingsFromAPI reads every greeting while importing and otherwise only the configured greeting types.
func ruleGreetingsFromAPI(api []client.RuleGreeting, prior []ruleGreetingModel, importing bool) []ruleGreetingModel {
	fromAPI := func(g client.RuleGreeting) ruleGreetingModel {
		return ruleGreetingModel{Type: types.StringValue(g.Type), PresetID: strOrNull(ruleRefID(g.Preset)), CustomID: strOrNull(ruleRefID(g.Custom))}
	}
	if prior == nil {
		if !importing || len(api) == 0 {
			return nil
		}
		out := make([]ruleGreetingModel, 0, len(api))
		for _, g := range api {
			out = append(out, fromAPI(g))
		}
		return out
	}
	byType := make(map[string]client.RuleGreeting, len(api))
	for _, g := range api {
		byType[g.Type] = g
	}
	out := make([]ruleGreetingModel, 0, len(prior))
	for _, p := range prior {
		g, ok := byType[p.Type.ValueString()]
		if !ok || (ruleRefID(g.Preset) == "" && ruleRefID(g.Custom) == "") {
			out = append(out, p)
			continue
		}
		out = append(out, fromAPI(g))
	}
	return out
}

var ruleGreetingTypes = []string{
	"Introductory", "Announcement", "AutomaticRecording", "BlockedCallersAll", "BlockedCallersSpecific", "BlockedNoCallerId",
	"BlockedPayPhones", "ConnectingMessage", "ConnectingAudio", "StartRecording", "StopRecording", "Voicemail", "Unavailable",
	"InterruptPrompt", "HoldMusic", "Company",
}

func ruleGreetingsAttribute() schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		Optional: true,
		MarkdownDescription: "Greetings played by this rule. Only the greeting types listed here are managed, every other " +
			"greeting of the rule is left as it is. Leave the attribute out to manage none.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"type": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "When the greeting is played. One of `" + strings.Join(ruleGreetingTypes, "`, `") + "`.",
					Validators:          []validator.String{stringvalidator.OneOf(ruleGreetingTypes...)},
				},
				"preset_id": schema.StringAttribute{
					Optional: true,
					MarkdownDescription: "Identifier of a standard RingCentral greeting. Set either `preset_id` or " +
						"`custom_id`.",
					Validators: []validator.String{
						stringvalidator.ExactlyOneOf(path.MatchRelative().AtParent().AtName("custom_id")),
					},
				},
				"custom_id": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Identifier of a custom greeting recording that was uploaded for this owner.",
				},
			},
		},
	}
}

func ruleQueueEventList(desc, targetName, targetDesc string) schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		Optional:            true,
		MarkdownDescription: desc,
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				targetName: schema.StringAttribute{Required: true, MarkdownDescription: targetDesc},
				"action": schema.StringAttribute{
					Required: true,
					MarkdownDescription: "Event that sends the call there: `HoldTimeExpiration` (waited too long), " +
						"`MaxCallers` (too many callers waiting) or `NoAnswer` (no member answered).",
					Validators: []validator.String{stringvalidator.OneOf(ruleQueueEvents...)},
				},
			},
		},
	}
}

func ruleQueueAttribute() schema.SingleNestedAttribute {
	str := func(desc string, values ...string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: desc + " One of `" + strings.Join(values, "`, `") + "`.",
			Validators:          []validator.String{stringvalidator.OneOf(values...)},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
		}
	}
	seconds := func(desc string, validators ...validator.Int64) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: desc,
			Validators:          validators,
			PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()},
		}
	}
	return schema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "How a call queue distributes calls, used with the `AgentQueue` action on a call queue " +
			"extension. Settings that are left out keep their current value. Leave the whole block out to manage none.",
		Attributes: map[string]schema.Attribute{
			"transfer_mode": str("Order in which members are rung: `Rotating` starts with the member who has been idle "+
				"longest, `Simultaneous` rings all members at once and `FixedOrder` follows `fixed_order_agent_ids`.",
				"Rotating", "Simultaneous", "FixedOrder"),
			"agent_timeout": seconds("Seconds a member is rung before the next member is tried."),
			"wrap_up_time": seconds("Seconds a member gets after a call before the next call arrives, from 0 to 300.",
				int64validator.Between(0, 300)),
			"hold_time": seconds("Longest time in seconds a caller waits for a member."),
			"max_callers": seconds("Most callers that can wait in the queue at once, at most 25.",
				int64validator.AtMost(25)),
			"max_callers_action": str("What happens to a new caller when the queue is full. `TransferToExtension` and "+
				"`UnconditionalForwarding` use the matching `MaxCallers` entry of `transfer` or `unconditional_forwarding`.",
				"Voicemail", "Announcement", "TransferToExtension", "UnconditionalForwarding"),
			"hold_time_expiration_action": str("What happens when a caller has waited for `hold_time`. `TransferToExtension` "+
				"and `UnconditionalForwarding` use the matching `HoldTimeExpiration` entry of `transfer` or "+
				"`unconditional_forwarding`.", "Voicemail", "TransferToExtension", "UnconditionalForwarding"),
			"no_answer_action": str("What happens when members are available but none answers, or all are busy. "+
				"RingCentral offers this for the business hours rule only, and with `Simultaneous` only the two wait options.",
				"WaitPrimaryMembers", "WaitPrimaryAndOverflowMembers", "Voicemail", "TransferToExtension", "UnconditionalForwarding"),
			"hold_audio_interruption_mode": str("When the hold music is interrupted by the interrupt prompt.",
				"Never", "WhenMusicEnds", "Periodically"),
			"hold_audio_interruption_period": seconds("Seconds between interrupt prompts when the mode is `Periodically`."),
			"transfer": ruleQueueEventList("Extensions that queue calls are sent to, one per event. Left alone when not set, "+
				"set to `[]` to remove all.", "extension_id", "Identifier of the extension the call is sent to."),
			"unconditional_forwarding": ruleQueueEventList("Outside phone numbers that queue calls are sent to, one per event. "+
				"Left alone when not set, set to `[]` to remove all.", "phone_number", "Phone number the call is sent to."),
			"fixed_order_agent_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				MarkdownDescription: "Extension ids of the queue members in the order they are rung with the `FixedOrder` " +
					"transfer mode. Left alone when not set.",
			},
		},
	}
}

func ruleForwardingAttribute() schema.SingleNestedAttribute {
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: desc,
			PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()},
		}
	}
	return schema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "How the user's apps and forwarding numbers ring, used with the `ForwardCalls` action. " +
			"Settings that are left out keep their current value. Leave the whole block out to manage none.",
		Attributes: map[string]schema.Attribute{
			"notify_my_soft_phones": flag("Whether the user's desktop and mobile apps ring."),
			"soft_phones_ring_count": schema.Int64Attribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Number of rings on the apps before the forwarding numbers start ringing. Only used " +
					"when `soft_phones_always_ring` is `false`, which RingCentral allows for a value above 1.",
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseNonNullStateForUnknown()},
			},
			"soft_phones_always_ring": flag("Whether the apps keep ringing until the end of the forwarding list. When `true`, " +
				"`soft_phones_ring_count` is ignored."),
			"soft_phones_position_top": schema.BoolAttribute{
				Optional: true,
				MarkdownDescription: "Whether the apps ring before (`true`) or after (`false`) the forwarding numbers. " +
					"Only applies when `notify_my_soft_phones` is `true`. Left alone when not set.",
			},
			"ringing_mode": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Whether the forwarding numbers ring one after the other (`Sequentially`) or all at " +
					"once (`Simultaneously`).",
				Validators:    []validator.String{stringvalidator.OneOf("Sequentially", "Simultaneously")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
			},
			"rules": schema.ListNestedAttribute{
				Optional: true,
				MarkdownDescription: "Ring groups of forwarding numbers, in the order they ring. Forwarding numbers that " +
					"are in no group do not ring. Left alone when not set, set to `[]` to remove all.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"index": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Position of the ring group in the forwarding list.",
						},
						"ring_count": schema.Int64Attribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Number of rings before the next ring group is tried.",
						},
						"enabled": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							MarkdownDescription: "Whether the ring group is active.",
						},
						"forwarding_number_ids": schema.SetAttribute{
							Required:    true,
							ElementType: types.StringType,
							Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
							MarkdownDescription: "Identifiers of the forwarding numbers that ring together in this group, " +
								"for example the `id` of a `ringcentral_forwarding_number`.",
						},
					},
				},
			},
		},
	}
}

func ruleVoicemailAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Whether unanswered calls go to voicemail and whose mailbox takes them. Left alone when not set.",
		Attributes: map[string]schema.Attribute{
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether callers can leave a voicemail message.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseNonNullStateForUnknown()},
			},
			"recipient_extension_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Identifier of the extension whose mailbox receives the messages.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseNonNullStateForUnknown()},
			},
		},
	}
}

// handlingAttributes returns the schema of handlingFields.
func handlingAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"transfer_extension_id": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Extension that calls go to when `call_handling_action` is `TransferToExtension`.",
		},
		"forwarding_number": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Phone number that calls go to when `call_handling_action` is `UnconditionalForwarding`.",
		},
		"screening": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Call screening: `Off`, `NoCallerId`, `UnknownCallerId` or `Always`.",
			Validators:          []validator.String{stringvalidator.OneOf("Off", "NoCallerId", "UnknownCallerId", "Always")},
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"queue":      ruleQueueAttribute(),
		"forwarding": ruleForwardingAttribute(),
		"voicemail":  ruleVoicemailAttribute(),
		"greetings":  ruleGreetingsAttribute(),
	}
}

// companyHandlingAttributes returns the schema of companyHandlingFields.
func companyHandlingAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"bypass_extension_id": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Extension that calls go to when `call_handling_action` is `Bypass`.",
		},
		"greetings": ruleGreetingsAttribute(),
	}
}

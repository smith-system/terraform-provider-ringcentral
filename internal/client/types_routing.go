package client

// ForwardingRule is one ring group of a forwarding list.
type ForwardingRule struct {
	Index             *int64 `json:"index,omitempty"`
	RingCount         *int64 `json:"ringCount,omitempty"`
	Enabled           *bool  `json:"enabled,omitempty"`
	ForwardingNumbers []Ref  `json:"forwardingNumbers"`
}

// RuleForwarding holds the settings of the ForwardCalls action of an answering rule.
type RuleForwarding struct {
	NotifyMySoftPhones    *bool             `json:"notifyMySoftPhones,omitempty"`
	SoftPhonesRingCount   *int64            `json:"softPhonesRingCount,omitempty"`
	SoftPhonesAlwaysRing  *bool             `json:"softPhonesAlwaysRing,omitempty"`
	SoftPhonesPositionTop *bool             `json:"softPhonesPositionTop,omitempty"`
	RingingMode           string            `json:"ringingMode,omitempty"`
	Rules                 *[]ForwardingRule `json:"rules,omitempty"`
}

// RuleQueueTransfer sends queue calls to an extension when an event happens.
type RuleQueueTransfer struct {
	Extension *Ref   `json:"extension,omitempty"`
	Action    string `json:"action,omitempty"`
}

// FixedOrderAgent is one member of a fixed order call queue with its position.
type FixedOrderAgent struct {
	Extension *Ref  `json:"extension,omitempty"`
	Index     int64 `json:"index"`
}

// RuleQueue holds the settings of the AgentQueue action of an answering rule.
type RuleQueue struct {
	TransferMode                string                     `json:"transferMode,omitempty"`
	Transfer                    *[]RuleQueueTransfer       `json:"transfer,omitempty"`
	NoAnswerAction              string                     `json:"noAnswerAction,omitempty"`
	FixedOrderAgents            *[]FixedOrderAgent         `json:"fixedOrderAgents,omitempty"`
	HoldAudioInterruptionMode   string                     `json:"holdAudioInterruptionMode,omitempty"`
	HoldAudioInterruptionPeriod *int64                     `json:"holdAudioInterruptionPeriod,omitempty"`
	HoldTimeExpirationAction    string                     `json:"holdTimeExpirationAction,omitempty"`
	AgentTimeout                *int64                     `json:"agentTimeout,omitempty"`
	WrapUpTime                  *int64                     `json:"wrapUpTime,omitempty"`
	HoldTime                    *int64                     `json:"holdTime,omitempty"`
	MaxCallers                  *int64                     `json:"maxCallers,omitempty"`
	MaxCallersAction            string                     `json:"maxCallersAction,omitempty"`
	UnconditionalForwarding     *[]UnconditionalForwarding `json:"unconditionalForwarding,omitempty"`
}

// RuleVoicemail says whether an answering rule takes messages and for whom.
type RuleVoicemail struct {
	Enabled   *bool `json:"enabled,omitempty"`
	Recipient *Ref  `json:"recipient,omitempty"`
}

// RuleGreeting is one greeting of an answering rule, either a preset or a custom recording.
type RuleGreeting struct {
	Type   string `json:"type"`
	Preset *Ref   `json:"preset,omitempty"`
	Custom *Ref   `json:"custom,omitempty"`
}

// CallQueueOverflow is the body and answer of the call queue overflow-settings endpoint.
type CallQueueOverflow struct {
	Enabled *bool `json:"enabled,omitempty"`
	Items   []Ref `json:"items"`
}

// ForwardingNumber is a forwarding or call flip number of an extension.
type ForwardingNumber struct {
	ID          ID     `json:"id,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
	Label       string `json:"label,omitempty"`
	Type        string `json:"type,omitempty"`
}

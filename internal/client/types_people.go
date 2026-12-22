package client

// AssignedRole is one role assigned to a user.
type AssignedRole struct {
	ID          ID     `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
}

// AssignedRoles is the body and answer of the assigned-role endpoint.
type AssignedRoles struct {
	Records []AssignedRole `json:"records"`
}

// CallerIDPhone names the phone number shown as caller ID.
type CallerIDPhone struct {
	ID          ID     `json:"id,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
}

// CallerIDSetting is the caller ID choice of one feature or device.
type CallerIDSetting struct {
	Type      string         `json:"type,omitempty"`
	PhoneInfo *CallerIDPhone `json:"phoneInfo,omitempty"`
}

// CallerIDByFeature is the caller ID of one telephony feature.
type CallerIDByFeature struct {
	Feature  string           `json:"feature"`
	CallerID *CallerIDSetting `json:"callerId,omitempty"`
}

// CallerIDByDevice is the caller ID of one device.
type CallerIDByDevice struct {
	Device   *Ref             `json:"device"`
	CallerID *CallerIDSetting `json:"callerId,omitempty"`
}

// CallerID is the body and answer of the extension caller-id endpoint.
type CallerID struct {
	ByDevice                        []CallerIDByDevice  `json:"byDevice,omitempty"`
	ByFeature                       []CallerIDByFeature `json:"byFeature,omitempty"`
	ExtensionNameForOutboundCalls   *bool               `json:"extensionNameForOutboundCalls,omitempty"`
	ExtensionNumberForInternalCalls *bool               `json:"extensionNumberForInternalCalls,omitempty"`
}

// PhoneNumberAssignment is the body of the v2 call that assigns a phone number.
type PhoneNumberAssignment struct {
	Type      string `json:"type,omitempty"`
	UsageType string `json:"usageType"`
	Extension *Ref   `json:"extension,omitempty"`
}

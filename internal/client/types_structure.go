package client

// SiteRegionalSettings holds the regional settings of a site as references.
type SiteRegionalSettings struct {
	HomeCountry      *Ref   `json:"homeCountry,omitempty"`
	Timezone         *Ref   `json:"timezone,omitempty"`
	Language         *Ref   `json:"language,omitempty"`
	GreetingLanguage *Ref   `json:"greetingLanguage,omitempty"`
	FormattingLocale *Ref   `json:"formattingLocale,omitempty"`
	TimeFormat       string `json:"timeFormat,omitempty"`
}

// SiteDetail is a site as read from or written to the sites endpoints.
type SiteDetail struct {
	ID               ID                    `json:"id,omitempty"`
	Name             string                `json:"name,omitempty"`
	ExtensionNumber  string                `json:"extensionNumber,omitempty"`
	CallerIDName     string                `json:"callerIdName,omitempty"`
	Email            string                `json:"email,omitempty"`
	Code             string                `json:"code,omitempty"`
	BusinessAddress  *Address              `json:"businessAddress,omitempty"`
	RegionalSettings *SiteRegionalSettings `json:"regionalSettings,omitempty"`
	Operator         *Ref                  `json:"operator,omitempty"`
}

// SiteIVRSettings holds the part of the site IVR settings this provider manages.
type SiteIVRSettings struct {
	TopMenu *Ref `json:"topMenu,omitempty"`
}

// MonitoringGroup is a call monitoring group.
type MonitoringGroup struct {
	ID   ID     `json:"id,omitempty"`
	Name string `json:"name"`
}

// MonitoringMember is one member of a call monitoring group with its permissions.
type MonitoringMember struct {
	ID          ID       `json:"id"`
	Permissions []string `json:"permissions"`
}

// MonitoringBulkAssign is the body of the call monitoring group bulk-assign endpoint.
type MonitoringBulkAssign struct {
	AddedExtensions   []MonitoringMember `json:"addedExtensions,omitempty"`
	UpdatedExtensions []MonitoringMember `json:"updatedExtensions,omitempty"`
	RemovedExtensions []MonitoringMember `json:"removedExtensions,omitempty"`
}

// PagingBulkAssign is the body of the paging-only group bulk-assign endpoint.
type PagingBulkAssign struct {
	AddedUserIDs     []string `json:"addedUserIds,omitempty"`
	RemovedUserIDs   []string `json:"removedUserIds,omitempty"`
	AddedDeviceIDs   []string `json:"addedDeviceIds,omitempty"`
	RemovedDeviceIDs []string `json:"removedDeviceIds,omitempty"`
}

// EmergencyAddress is the default address form of an emergency response location.
type EmergencyAddress struct {
	Country      string `json:"country,omitempty"`
	State        string `json:"state,omitempty"`
	City         string `json:"city,omitempty"`
	Street       string `json:"street,omitempty"`
	Street2      string `json:"street2,omitempty"`
	Zip          string `json:"zip,omitempty"`
	CustomerName string `json:"customerName,omitempty"`
}

// EmergencyLocation is a company emergency response location.
type EmergencyLocation struct {
	ID            ID                `json:"id,omitempty"`
	Name          string            `json:"name,omitempty"`
	Address       *EmergencyAddress `json:"address,omitempty"`
	Site          *Ref              `json:"site,omitempty"`
	AddressStatus string            `json:"addressStatus,omitempty"`
	UsageStatus   string            `json:"usageStatus,omitempty"`
	Visibility    string            `json:"visibility,omitempty"`
}

// EmergencyLocationDeletion is the multi-status answer of an emergency location delete call.
type EmergencyLocationDeletion struct {
	Deletion           string `json:"deletion,omitempty"`
	EmergencyLocations []struct {
		ID       ID     `json:"id,omitempty"`
		Deletion string `json:"deletion,omitempty"`
		Errors   struct {
			ErrorCode string `json:"errorCode,omitempty"`
			Message   string `json:"message,omitempty"`
		} `json:"errors"`
	} `json:"emergencyLocations,omitempty"`
}

// CustomField is a custom field definition.
type CustomField struct {
	ID          ID     `json:"id,omitempty"`
	Category    string `json:"category,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

// MessageTemplateBody holds the text of a message template.
type MessageTemplateBody struct {
	Text string `json:"text"`
}

// MessageTemplate is a company text message template.
type MessageTemplate struct {
	ID          ID                   `json:"id,omitempty"`
	DisplayName string               `json:"displayName,omitempty"`
	Body        *MessageTemplateBody `json:"body,omitempty"`
	Scope       string               `json:"scope,omitempty"`
	Site        *Ref                 `json:"site,omitempty"`
}

// OnDemandRecording holds the on demand call recording settings.
type OnDemandRecording struct {
	Enabled         *bool  `json:"enabled,omitempty"`
	RetentionPeriod *int64 `json:"retentionPeriod,omitempty"`
}

// AutomaticRecording holds the automatic call recording settings.
type AutomaticRecording struct {
	Enabled                  *bool  `json:"enabled,omitempty"`
	OutboundCallTones        *bool  `json:"outboundCallTones,omitempty"`
	OutboundCallAnnouncement *bool  `json:"outboundCallAnnouncement,omitempty"`
	AllowMute                *bool  `json:"allowMute,omitempty"`
	RetentionPeriod          *int64 `json:"retentionPeriod,omitempty"`
	MaxNumberLimit           *int64 `json:"maxNumberLimit,omitempty"`
}

// CallRecordingSettings is the body and answer of the account call-recording endpoint.
type CallRecordingSettings struct {
	OnDemand  *OnDemandRecording  `json:"onDemand,omitempty"`
	Automatic *AutomaticRecording `json:"automatic,omitempty"`
}

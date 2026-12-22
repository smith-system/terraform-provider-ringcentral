package client

import (
	"bytes"
	"encoding/json"
)

// ID is an identifier that RingCentral sends as either a JSON string or a JSON number.
type ID string

// UnmarshalJSON accepts both quoted and bare identifiers.
func (i *ID) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*i = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*i = ID(s)
		return nil
	}
	*i = ID(b)
	return nil
}

// Ref points at another object by id.
type Ref struct {
	ID ID `json:"id,omitempty"`
}

// NamedRef is a reference that also carries display fields on read.
type NamedRef struct {
	ID              ID     `json:"id,omitempty"`
	Name            string `json:"name,omitempty"`
	ExtensionNumber string `json:"extensionNumber,omitempty"`
}

// Named is the common id and name pair used by dictionaries.
type Named struct {
	ID   ID     `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// Country is a home country entry.
type Country struct {
	ID      ID     `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	IsoCode string `json:"isoCode,omitempty"`
}

// Locale is a language entry.
type Locale struct {
	ID         ID     `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	LocaleCode string `json:"localeCode,omitempty"`
}

// RegionalSettings holds the regional defaults of an account, site or extension.
type RegionalSettings struct {
	HomeCountry *Country `json:"homeCountry,omitempty"`
	Timezone    *Named   `json:"timezone,omitempty"`
	Language    *Locale  `json:"language,omitempty"`
	TimeFormat  string   `json:"timeFormat,omitempty"`
}

// ServicePlan names the plan an account is on.
type ServicePlan struct {
	ID      ID     `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Edition string `json:"edition,omitempty"`
}

// BillingPlan describes the billing cycle of an account.
type BillingPlan struct {
	ID                 ID     `json:"id,omitempty"`
	Name               string `json:"name,omitempty"`
	DurationUnit       string `json:"durationUnit,omitempty"`
	Duration           int64  `json:"duration,omitempty"`
	Type               string `json:"type,omitempty"`
	IncludedPhoneLines int64  `json:"includedPhoneLines,omitempty"`
}

// ServiceFeature is one feature flag of the account.
type ServiceFeature struct {
	FeatureName string `json:"featureName"`
	Enabled     bool   `json:"enabled"`
}

// AccountLimits holds the plan limits of an account.
type AccountLimits struct {
	FreeSoftPhoneLinesPerExtension int64 `json:"freeSoftPhoneLinesPerExtension,omitempty"`
	MeetingSize                    int64 `json:"meetingSize,omitempty"`
	CloudRecordingStorage          int64 `json:"cloudRecordingStorage,omitempty"`
	MaxMonitoredExtensionsPerUser  int64 `json:"maxMonitoredExtensionsPerUser,omitempty"`
	MaxExtensionNumberLength       int64 `json:"maxExtensionNumberLength,omitempty"`
}

// ServiceInfo is the answer of the service-info endpoint.
type ServiceInfo struct {
	ServicePlanName string           `json:"servicePlanName,omitempty"`
	ServicePlan     *ServicePlan     `json:"servicePlan,omitempty"`
	BillingPlan     *BillingPlan     `json:"billingPlan,omitempty"`
	Brand           *Named           `json:"brand,omitempty"`
	Limits          *AccountLimits   `json:"limits,omitempty"`
	ServiceFeatures []ServiceFeature `json:"serviceFeatures,omitempty"`
}

// AccountInfo is the answer of the account endpoint.
type AccountInfo struct {
	ID               ID                `json:"id"`
	MainNumber       string            `json:"mainNumber,omitempty"`
	Status           string            `json:"status,omitempty"`
	SetupWizardState string            `json:"setupWizardState,omitempty"`
	Operator         *NamedRef         `json:"operator,omitempty"`
	ServiceInfo      *ServiceInfo      `json:"serviceInfo,omitempty"`
	RegionalSettings *RegionalSettings `json:"regionalSettings,omitempty"`
	Limits           *AccountLimits    `json:"limits,omitempty"`
}

// Contact is the contact block of an extension.
type Contact struct {
	FirstName     string `json:"firstName,omitempty"`
	LastName      string `json:"lastName,omitempty"`
	Company       string `json:"company,omitempty"`
	JobTitle      string `json:"jobTitle,omitempty"`
	Email         string `json:"email,omitempty"`
	BusinessPhone string `json:"businessPhone,omitempty"`
	MobilePhone   string `json:"mobilePhone,omitempty"`
	Department    string `json:"department,omitempty"`
}

// Extension is an extension as read from or written to the extension endpoints.
type Extension struct {
	ID              ID       `json:"id,omitempty"`
	ExtensionNumber string   `json:"extensionNumber,omitempty"`
	Name            string   `json:"name,omitempty"`
	Type            string   `json:"type,omitempty"`
	Status          string   `json:"status,omitempty"`
	Hidden          *bool    `json:"hidden,omitempty"`
	Contact         *Contact `json:"contact,omitempty"`
	Site            *Named   `json:"site,omitempty"`
}

// PhoneNumber is a company or extension number from the v2 inventory.
type PhoneNumber struct {
	ID          ID        `json:"id"`
	PhoneNumber string    `json:"phoneNumber,omitempty"`
	Type        string    `json:"type,omitempty"`
	UsageType   string    `json:"usageType,omitempty"`
	TollType    string    `json:"tollType,omitempty"`
	Status      string    `json:"status,omitempty"`
	Label       string    `json:"label,omitempty"`
	Primary     *bool     `json:"primary,omitempty"`
	Extension   *NamedRef `json:"extension,omitempty"`
}

// Address is a postal address.
type Address struct {
	Country string `json:"country,omitempty"`
	State   string `json:"state,omitempty"`
	City    string `json:"city,omitempty"`
	Street  string `json:"street,omitempty"`
	Zip     string `json:"zip,omitempty"`
}

// Site is a site of a multi-site account.
type Site struct {
	ID               ID                `json:"id"`
	Name             string            `json:"name,omitempty"`
	ExtensionNumber  string            `json:"extensionNumber,omitempty"`
	CallerIDName     string            `json:"callerIdName,omitempty"`
	Code             string            `json:"code,omitempty"`
	BusinessAddress  *Address          `json:"businessAddress,omitempty"`
	RegionalSettings *RegionalSettings `json:"regionalSettings,omitempty"`
}

// ServiceLevelSettings holds the service level targets of a call queue.
type ServiceLevelSettings struct {
	SLAGoal                   *int64 `json:"slaGoal,omitempty"`
	SLAThresholdSeconds       *int64 `json:"slaThresholdSeconds,omitempty"`
	IncludeAbandonedCalls     *bool  `json:"includeAbandonedCalls,omitempty"`
	AbandonedThresholdSeconds *int64 `json:"abandonedThresholdSeconds,omitempty"`
}

// CallQueue is a call queue as read from or written to the call-queues endpoints.
type CallQueue struct {
	ID                   ID                    `json:"id,omitempty"`
	ExtensionNumber      string                `json:"extensionNumber,omitempty"`
	Name                 string                `json:"name,omitempty"`
	Status               string                `json:"status,omitempty"`
	SubType              string                `json:"subType,omitempty"`
	EditableMemberStatus *bool                 `json:"editableMemberStatus,omitempty"`
	AlertTimer           *int64                `json:"alertTimer,omitempty"`
	ServiceLevelSettings *ServiceLevelSettings `json:"serviceLevelSettings,omitempty"`
}

// CallQueueMember is one member of a call queue.
type CallQueueMember struct {
	ID              ID     `json:"id"`
	ExtensionNumber string `json:"extensionNumber,omitempty"`
}

// BulkAssign is the body of the call queue bulk-assign endpoint.
type BulkAssign struct {
	AddedExtensionIDs   []string `json:"addedExtensionIds,omitempty"`
	RemovedExtensionIDs []string `json:"removedExtensionIds,omitempty"`
}

// IVRPrompt is the prompt of an IVR menu.
type IVRPrompt struct {
	Mode     string `json:"mode,omitempty"`
	Audio    *Ref   `json:"audio,omitempty"`
	Text     string `json:"text,omitempty"`
	Language *Ref   `json:"language,omitempty"`
}

// IVRAction is one key press handler of an IVR menu.
type IVRAction struct {
	Input       string `json:"input"`
	Action      string `json:"action"`
	Extension   *Ref   `json:"extension,omitempty"`
	PhoneNumber string `json:"phoneNumber,omitempty"`
}

// IVRMenu is an IVR menu as read from or written to the ivr-menus endpoints.
type IVRMenu struct {
	ID              ID           `json:"id,omitempty"`
	Name            string       `json:"name,omitempty"`
	ExtensionNumber string       `json:"extensionNumber,omitempty"`
	Site            *Ref         `json:"site,omitempty"`
	Prompt          *IVRPrompt   `json:"prompt,omitempty"`
	Actions         *[]IVRAction `json:"actions,omitempty"`
}

// Permission is one permission of a user role.
type Permission struct {
	ID ID `json:"id"`
}

// UserRole is a standard or custom user role.
type UserRole struct {
	ID             ID           `json:"id,omitempty"`
	DisplayName    string       `json:"displayName,omitempty"`
	Description    string       `json:"description,omitempty"`
	SiteCompatible *bool        `json:"siteCompatible,omitempty"`
	Custom         *bool        `json:"custom,omitempty"`
	Scope          string       `json:"scope,omitempty"`
	Hidden         *bool        `json:"hidden,omitempty"`
	Permissions    []Permission `json:"permissions,omitempty"`
}

// TimeInterval is a from and to pair in hh:mm.
type TimeInterval struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// WeeklyRanges holds the time intervals of each weekday.
type WeeklyRanges struct {
	Monday    []TimeInterval `json:"monday,omitempty"`
	Tuesday   []TimeInterval `json:"tuesday,omitempty"`
	Wednesday []TimeInterval `json:"wednesday,omitempty"`
	Thursday  []TimeInterval `json:"thursday,omitempty"`
	Friday    []TimeInterval `json:"friday,omitempty"`
	Saturday  []TimeInterval `json:"saturday,omitempty"`
	Sunday    []TimeInterval `json:"sunday,omitempty"`
}

// Schedule says when a rule or business hours apply.
type Schedule struct {
	WeeklyRanges *WeeklyRanges  `json:"weeklyRanges,omitempty"`
	Ranges       []TimeInterval `json:"ranges,omitempty"`
	Ref          string         `json:"ref,omitempty"`
}

// BusinessHours is the body and answer of the business-hours endpoints.
type BusinessHours struct {
	Schedule *Schedule `json:"schedule"`
}

// Caller is one caller an answering rule applies to.
type Caller struct {
	CallerID string `json:"callerId,omitempty"`
	Name     string `json:"name,omitempty"`
}

// CalledNumber is one dialled number an answering rule applies to.
type CalledNumber struct {
	PhoneNumber string `json:"phoneNumber,omitempty"`
}

// Transfer is the transfer target of an extension answering rule.
type Transfer struct {
	Extension *Ref `json:"extension,omitempty"`
}

// UnconditionalForwarding is the external target of an extension answering rule.
type UnconditionalForwarding struct {
	PhoneNumber string `json:"phoneNumber,omitempty"`
	Action      string `json:"action,omitempty"`
}

// AnsweringRule covers the fields of company and extension answering rules that this provider manages.
type AnsweringRule struct {
	ID                      ID                       `json:"id,omitempty"`
	Type                    string                   `json:"type,omitempty"`
	Name                    string                   `json:"name,omitempty"`
	Enabled                 *bool                    `json:"enabled,omitempty"`
	Callers                 *[]Caller                `json:"callers,omitempty"`
	CalledNumbers           *[]CalledNumber          `json:"calledNumbers,omitempty"`
	Schedule                *Schedule                `json:"schedule,omitempty"`
	CallHandlingAction      string                   `json:"callHandlingAction,omitempty"`
	Extension               *Ref                     `json:"extension,omitempty"`
	Transfer                *Transfer                `json:"transfer,omitempty"`
	UnconditionalForwarding *UnconditionalForwarding `json:"unconditionalForwarding,omitempty"`
	Screening               string                   `json:"screening,omitempty"`
	Queue                   *RuleQueue               `json:"queue,omitempty"`
	Forwarding              *RuleForwarding          `json:"forwarding,omitempty"`
	Voicemail               *RuleVoicemail           `json:"voicemail,omitempty"`
	Greetings               []RuleGreeting           `json:"greetings,omitempty"`
	ShowInactiveNumbers     *bool                    `json:"showInactiveNumbers,omitempty"`
}

package client

// PromptInfo is an uploaded IVR prompt.
type PromptInfo struct {
	ID          ID     `json:"id,omitempty"`
	URI         string `json:"uri,omitempty"`
	Filename    string `json:"filename,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	ContentURI  string `json:"contentUri,omitempty"`
}

// PromptRename is the body that renames an IVR prompt.
type PromptRename struct {
	Filename string `json:"filename"`
}

// CustomGreeting is a custom greeting uploaded for an extension.
type CustomGreeting struct {
	ID            ID     `json:"id,omitempty"`
	URI           string `json:"uri,omitempty"`
	Type          string `json:"type,omitempty"`
	ContentType   string `json:"contentType,omitempty"`
	ContentURI    string `json:"contentUri,omitempty"`
	AnsweringRule *Ref   `json:"answeringRule,omitempty"`
}

package rcmock

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
)

const (
	collPrompts   = "ivr-prompts"
	collGreetings = "greetings"
	collUploads   = "audio-uploads"
	collAudioOpts = "audio-options"
)

func init() { registrars = append(registrars, registerAudio) }

// AudioUpload is what the mock kept of one uploaded audio file.
type AudioUpload struct {
	FileName    string
	ContentType string
	Size        int
	SHA256      string
	Fields      map[string]string
}

// AudioUpload returns the upload stored under a prompt id or under "<extension id>/<greeting id>".
func (s *Server) AudioUpload(id string) (AudioUpload, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	up, ok := s.store[collUploads][id]["upload"].(AudioUpload)
	return up, ok
}

// UsePromptUploadName makes new IVR prompts take the name of the uploaded file and ignore the name field.
func (s *Server) UsePromptUploadName() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.coll(collAudioOpts)["prompts"] = object{"uploadName": true}
}

func registerAudio(s *Server) {
	s.coll(collPrompts)["6001"] = object{"id": "6001", "filename": "welcome.mp3", "contentType": "audio/mpeg"}
	s.coll(collGreetings)["1001/6101"] = object{
		"id": "6101", "type": "Voicemail", "contentType": "audio/wav", "answeringRule": object{"id": "business-hours-rule"},
	}
	s.on(http.MethodGet, v1("/ivr-prompts"), listPrompts)
	s.on(http.MethodPost, v1("/ivr-prompts"), createPrompt)
	s.on(http.MethodGet, v1("/ivr-prompts/([^/]+)"), prompt)
	s.on(http.MethodPut, v1("/ivr-prompts/([^/]+)"), prompt)
	s.on(http.MethodDelete, v1("/ivr-prompts/([^/]+)"), prompt)
	s.on(http.MethodPost, v1("/extension/([^/]+)/greeting"), createGreeting)
	s.on(http.MethodGet, v1("/extension/([^/]+)/greeting/([^/]+)"), greeting)
}

// parseUpload splits a multipart body into its text fields and the file sent in fileField, or says what is wrong.
func parseUpload(r *http.Request, raw []byte, fileField string) (AudioUpload, string) {
	up := AudioUpload{Fields: map[string]string{}}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		return up, "Request body is not multipart"
	}
	found := false
	reader := multipart.NewReader(bytes.NewReader(raw), params["boundary"])
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return up, "Request body is not valid multipart"
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return up, "Request body is not valid multipart"
		}
		if part.FormName() != fileField {
			up.Fields[part.FormName()] = string(data)
			continue
		}
		sum := sha256.Sum256(data)
		up.FileName, up.ContentType, up.Size, up.SHA256 = part.FileName(), part.Header.Get("Content-Type"), len(data), hex.EncodeToString(sum[:])
		found = true
	}
	switch {
	case !found || up.Size == 0:
		return up, "Parameter [" + fileField + "] value is invalid: attachment cannot be empty"
	case up.ContentType != "audio/mpeg" && up.ContentType != "audio/wav":
		return up, "Parameter [" + fileField + "] value is invalid: only audio files are supported"
	}
	return up, ""
}

func (s *Server) promptOut(p object) object {
	id, _ := p["id"].(string)
	uri := s.URL + prefixV1 + "/ivr-prompts/" + id
	return object{"uri": uri, "id": id, "filename": p["filename"], "contentType": p["contentType"], "contentUri": uri + "/content"}
}

func listPrompts(s *Server, w http.ResponseWriter, r *http.Request, _ []string, _ object, _ []byte) {
	var records []any
	for _, id := range sortedKeys(s.coll(collPrompts)) {
		records = append(records, s.promptOut(s.coll(collPrompts)[id]))
	}
	s.list(w, r, records)
}

func createPrompt(s *Server, w http.ResponseWriter, r *http.Request, _ []string, _ object, raw []byte) {
	up, problem := parseUpload(r, raw, "attachment")
	if problem != "" {
		apiError(w, http.StatusBadRequest, "CMN-101", problem)
		return
	}
	name := up.Fields["name"]
	if name == "" || s.coll(collAudioOpts)["prompts"]["uploadName"] == true {
		name = up.FileName
	}
	id := s.newID()
	p := object{"id": id, "filename": name, "contentType": up.ContentType}
	s.coll(collPrompts)[id] = p
	s.coll(collUploads)[id] = object{"upload": up}
	writeJSON(w, http.StatusOK, s.promptOut(p))
}

func prompt(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
	p, ok := s.coll(collPrompts)[m[1]]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case http.MethodPut:
		name, _ := body["filename"].(string)
		if name == "" {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [filename] value is invalid")
			return
		}
		p["filename"] = name
	case http.MethodDelete:
		delete(s.coll(collPrompts), m[1])
		writeJSON(w, http.StatusNoContent, nil)
		return
	}
	writeJSON(w, http.StatusOK, s.promptOut(p))
}

var greetingTypes = []string{
	"Introductory", "Announcement", "ConnectingMessage", "ConnectingAudio", "Voicemail", "Unavailable", "HoldMusic", "TemplateGreeting",
}

func (s *Server) greetingOut(ext string, g object) object {
	id, _ := g["id"].(string)
	uri := s.URL + prefixV1 + "/extension/" + ext + "/greeting/" + id
	out := object{"uri": uri, "id": id, "type": g["type"], "contentType": g["contentType"], "contentUri": uri + "/content"}
	if rule, ok := g["answeringRule"].(object); ok {
		ruleID, _ := rule["id"].(string)
		out["answeringRule"] = object{"id": ruleID, "uri": s.URL + prefixV1 + "/extension/" + ext + "/answering-rule/" + ruleID}
	}
	return out
}

func createGreeting(s *Server, w http.ResponseWriter, r *http.Request, m []string, _ object, raw []byte) {
	ext := m[1]
	if s.extensions[ext] == nil {
		notFound(w)
		return
	}
	up, problem := parseUpload(r, raw, "binary")
	if problem != "" {
		apiError(w, http.StatusBadRequest, "CMN-101", problem)
		return
	}
	if !contains(greetingTypes, up.Fields["type"]) {
		apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [type] value is invalid")
		return
	}
	id := s.newID()
	g := object{"id": id, "type": up.Fields["type"], "contentType": up.ContentType}
	if r.URL.Query().Get("apply") != "false" {
		rule := up.Fields["answeringRuleId"]
		_, custom := s.rules[ext][rule]
		if rule != "business-hours-rule" && rule != "after-hours-rule" && !custom {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [answeringRuleId] value is invalid")
			return
		}
		g["answeringRule"] = object{"id": rule}
	}
	s.coll(collGreetings)[ext+"/"+id] = g
	s.coll(collUploads)[ext+"/"+id] = object{"upload": up}
	writeJSON(w, http.StatusOK, s.greetingOut(ext, g))
}

func greeting(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
	g, ok := s.coll(collGreetings)[m[1]+"/"+m[2]]
	if !ok {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, s.greetingOut(m[1], g))
}

package rcmock

import (
	"fmt"
	"net/http"
)

var callerIDFeatures = []string{
	"RingOut", "RingMe", "CallFlip", "FaxNumber", "AdditionalSoftphone", "Alternate", "CommonPhone", "MobileApp", "Delegated",
}

func init() { registrars = append(registrars, registerPeople) }

func registerPeople(s *Server) {
	numbers := s.coll("phone-numbers")
	numbers["7001"] = object{"id": "7001", "phoneNumber": "+15555550100", "type": "VoiceFax", "usageType": "MainCompanyNumber",
		"tollType": "Toll", "status": "Normal", "primary": true}
	numbers["7002"] = object{"id": "7002", "phoneNumber": "+15555550101", "type": "VoiceFax", "usageType": "DirectNumber",
		"tollType": "Toll", "status": "Normal", "label": "Avery direct", "extension": object{"id": "1001", "extensionNumber": "101"}}
	numbers["7003"] = object{"id": "7003", "phoneNumber": "+18005550102", "type": "VoiceOnly", "usageType": "CompanyNumber",
		"tollType": "TollFree", "status": "Normal"}
	s.coll("licences")["user"] = object{"free": 5}
	s.coll("assigned-roles")["1001"] = object{"records": []any{s.roleRecord("1")}}
	s.coll("devices")["8001"] = object{"id": "8001", "name": "Avery desk phone", "extension": "1001"}
	s.coll("devices")["8002"] = object{"id": "8002", "name": "Jordan desk phone", "extension": "1002"}

	s.on(http.MethodPost, v1("/extension"), createUser)
	s.on(http.MethodGet, v1("/extension/([^/]+)/assigned-role"), readAssignedRoles)
	s.on(http.MethodPut, v1("/extension/([^/]+)/assigned-role"), writeAssignedRoles)
	s.on(http.MethodGet, v1("/extension/([^/]+)/caller-id"), readCallerID)
	s.on(http.MethodPut, v1("/extension/([^/]+)/caller-id"), writeCallerID)
	s.on(http.MethodGet, v2("/phone-numbers"), listPhoneNumbers)
	s.on(http.MethodGet, v1("/phone-number/([^/]+)"), readPhoneNumber)
	s.on(http.MethodPatch, v2("/phone-numbers/([^/]+)"), assignPhoneNumber)
}

// AddPhoneNumber puts one more unassigned number into the inventory of the mock account.
func (s *Server) AddPhoneNumber(id, number string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.coll("phone-numbers")[id] = object{"id": id, "phoneNumber": number, "type": "VoiceFax", "usageType": "Inventory",
		"tollType": "Toll", "status": "Normal"}
}

// FreezePhoneNumberList makes the number list keep answering with today's data, as a list read earlier in a run would.
func (s *Server) FreezePhoneNumberList() {
	s.mu.Lock()
	defer s.mu.Unlock()
	frozen := s.coll("phone-numbers-frozen")
	for id, n := range s.coll("phone-numbers") {
		copied := object{}
		merge(copied, n)
		copied["id"] = n["id"]
		frozen[id] = copied
	}
}

// MovePhoneNumber assigns a number to an extension behind the provider's back.
func (s *Server) MovePhoneNumber(id, extensionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.coll("phone-numbers")[id]
	n["usageType"] = "DirectNumber"
	n["extension"] = object{"id": extensionID, "extensionNumber": s.extensions[extensionID]["extensionNumber"]}
}

// SetFreeUserLicences sets how many more users the mock account lets a caller create.
func (s *Server) SetFreeUserLicences(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.coll("licences")["user"]["free"] = n
}

func invalid(w http.ResponseWriter, msg string) {
	apiError(w, http.StatusBadRequest, "CMN-101", msg)
}

func createUser(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
	if body["type"] != "User" {
		s.createExtension(w, body)
		return
	}
	contact, _ := body["contact"].(object)
	for _, field := range []string{"firstName", "lastName", "email"} {
		if v, _ := contact[field].(string); v == "" {
			invalid(w, "Parameter [contact."+field+"] value is invalid")
			return
		}
	}
	licences := s.coll("licences")["user"]
	free, _ := licences["free"].(int)
	if free < 1 {
		apiError(w, http.StatusBadRequest, "MOCK-LICENCE", "The account has no free user licence")
		return
	}
	id := s.newID()
	number, _ := body["extensionNumber"].(string)
	if number == "" {
		number = "1" + id[len(id)-3:]
	}
	for _, other := range s.extensions {
		if other["extensionNumber"] == number {
			invalid(w, "Extension number "+number+" is already in use")
			return
		}
	}
	ext := object{
		"id": num(id), "extensionNumber": number, "name": fmt.Sprint(contact["firstName"], " ", contact["lastName"]),
		"type": "User", "status": "NotActivated", "hidden": false, "contact": contact,
		"site": object{"id": "main-site", "name": "Main Site"},
	}
	if status, ok := body["status"].(string); ok {
		ext["status"] = status
	}
	if site, ok := body["site"].(object); ok {
		ext["site"] = site
	}
	licences["free"] = free - 1
	s.extensions[id] = ext
	writeJSON(w, http.StatusOK, ext)
}

func (s *Server) roleRecord(id string) object {
	role := s.roles[id]
	return object{"id": id, "displayName": role["displayName"], "autoAssigned": false,
		"siteCompatible": role["siteCompatible"], "siteRestricted": false}
}

func (s *Server) assignedRoles(extensionID string) object {
	assigned := s.coll("assigned-roles")
	if assigned[extensionID] == nil {
		assigned[extensionID] = object{"records": []any{s.roleRecord("9001")}}
	}
	return assigned[extensionID]
}

func readAssignedRoles(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
	if s.extensions[m[1]] == nil {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, s.assignedRoles(m[1]))
}

func writeAssignedRoles(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
	if s.extensions[m[1]] == nil {
		notFound(w)
		return
	}
	sent, _ := body["records"].([]any)
	if len(sent) == 0 {
		invalid(w, "A user must have at least one role")
		return
	}
	records := make([]any, 0, len(sent))
	for _, item := range sent {
		record, _ := item.(object)
		id := fmt.Sprint(record["id"])
		if s.roles[id] == nil {
			invalid(w, "Role "+id+" does not exist")
			return
		}
		records = append(records, s.roleRecord(id))
	}
	s.coll("assigned-roles")[m[1]] = object{"records": records}
	writeJSON(w, http.StatusOK, s.assignedRoles(m[1]))
}

func (s *Server) mainNumberCallerID() object {
	return object{"type": "PhoneNumber", "phoneInfo": object{"id": "7001", "phoneNumber": "+15555550100"}}
}

func (s *Server) callerID(extensionID string) object {
	all := s.coll("caller-id")
	if all[extensionID] != nil {
		return all[extensionID]
	}
	features := make([]any, 0, len(callerIDFeatures))
	for _, feature := range callerIDFeatures {
		features = append(features, object{"feature": feature, "callerId": s.mainNumberCallerID()})
	}
	devices := []any{}
	for _, id := range sortedKeys(s.coll("devices")) {
		if device := s.coll("devices")[id]; device["extension"] == extensionID {
			devices = append(devices, object{"device": object{"id": id, "name": device["name"]}, "callerId": s.mainNumberCallerID()})
		}
	}
	all[extensionID] = object{"byFeature": features, "byDevice": devices,
		"extensionNameForOutboundCalls": false, "extensionNumberForInternalCalls": true}
	return all[extensionID]
}

func readCallerID(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
	if s.extensions[m[1]] == nil {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, s.callerID(m[1]))
}

// callerIDSetting checks one sent caller ID and returns what the mock stores for it.
func (s *Server) callerIDSetting(sent any, current object, allowLocation bool) (object, string) {
	setting, _ := sent.(object)
	kind, _ := setting["type"].(string)
	switch kind {
	case "":
		kind = "PhoneNumber"
	case "PhoneNumber", "Blocked":
	case "CurrentLocation":
		if !allowLocation {
			return nil, "CurrentLocation is supported for the RingOut feature only"
		}
	default:
		return nil, "Parameter [callerId.type] value is invalid"
	}
	out := object{"type": kind}
	if kind != "PhoneNumber" {
		return out, ""
	}
	if previous, ok := current["phoneInfo"]; ok {
		out["phoneInfo"] = previous
	}
	if phone, ok := setting["phoneInfo"].(object); ok {
		number := s.coll("phone-numbers")[fmt.Sprint(phone["id"])]
		if number == nil {
			return nil, "Phone number " + fmt.Sprint(phone["id"]) + " does not exist"
		}
		out["phoneInfo"] = object{"id": number["id"], "phoneNumber": number["phoneNumber"]}
	}
	return out, ""
}

func writeCallerID(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
	if s.extensions[m[1]] == nil {
		notFound(w)
		return
	}
	stored := s.callerID(m[1])
	apply := func(sent any, list string, key func(entry object) string, allowLocation func(string) bool) string {
		items, _ := sent.([]any)
		for _, item := range items {
			entry, _ := item.(object)
			wanted := key(entry)
			var target object
			candidates, _ := stored[list].([]any)
			for _, candidate := range candidates {
				if c, ok := candidate.(object); ok && key(c) == wanted {
					target = c
				}
			}
			if target == nil {
				return "Unknown entry " + wanted + " in " + list
			}
			current, _ := target["callerId"].(object)
			setting, msg := s.callerIDSetting(entry["callerId"], current, allowLocation(wanted))
			if msg != "" {
				return msg
			}
			target["callerId"] = setting
		}
		return ""
	}
	byFeature := func(entry object) string { return fmt.Sprint(entry["feature"]) }
	byDevice := func(entry object) string {
		device, _ := entry["device"].(object)
		return fmt.Sprint(device["id"])
	}
	msg := apply(body["byFeature"], "byFeature", byFeature, func(feature string) bool { return feature == "RingOut" })
	if msg == "" {
		msg = apply(body["byDevice"], "byDevice", byDevice, func(string) bool { return false })
	}
	if msg != "" {
		invalid(w, msg)
		return
	}
	for _, flag := range []string{"extensionNameForOutboundCalls", "extensionNumberForInternalCalls"} {
		if v, ok := body[flag].(bool); ok {
			stored[flag] = v
		}
	}
	writeJSON(w, http.StatusOK, stored)
}

// numberMatches compares a number with a search value in which each * stands for one digit.
func numberMatches(pattern, number string) bool {
	if pattern == "" {
		return true
	}
	if len(pattern) != len(number) {
		return false
	}
	for i := range pattern {
		if pattern[i] != '*' && pattern[i] != number[i] {
			return false
		}
	}
	return true
}

func listPhoneNumbers(s *Server, w http.ResponseWriter, r *http.Request, _ []string, _ object, _ []byte) {
	q := r.URL.Query()
	usage, toll, status, search := q["usageType"], q.Get("tollType"), q.Get("status"), q.Get("phoneNumber")
	numbers := s.coll("phone-numbers")
	if frozen := s.coll("phone-numbers-frozen"); len(frozen) > 0 {
		numbers = frozen
	}
	var records []any
	for _, id := range sortedKeys(numbers) {
		n := numbers[id]
		if (len(usage) == 0 || contains(usage, fmt.Sprint(n["usageType"]))) && (toll == "" || toll == n["tollType"]) &&
			(status == "" || status == n["status"]) && numberMatches(search, fmt.Sprint(n["phoneNumber"])) {
			records = append(records, n)
		}
	}
	s.list(w, r, records)
}

// readPhoneNumber is the single number read, which like the real one does not know inventory numbers.
func readPhoneNumber(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
	n := s.coll("phone-numbers")[m[1]]
	if n == nil || n["usageType"] == "Inventory" {
		notFound(w)
		return
	}
	out := object{}
	merge(out, n)
	out["id"] = num(m[1])
	writeJSON(w, http.StatusOK, out)
}

func assignPhoneNumber(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
	number := s.coll("phone-numbers")[m[1]]
	if number == nil {
		notFound(w)
		return
	}
	usage, _ := body["usageType"].(string)
	target, _ := body["extension"].(object)
	switch usage {
	case "DirectNumber", "PhoneLine":
		ext := s.extensions[fmt.Sprint(target["id"])]
		if ext == nil {
			invalid(w, "Parameter [extension.id] value is invalid")
			return
		}
		number["extension"] = object{"id": fmt.Sprint(target["id"]), "extensionNumber": ext["extensionNumber"]}
	case "MainCompanyNumber", "CompanyNumber":
		delete(number, "extension")
	default:
		invalid(w, "Parameter [usageType] value is invalid")
		return
	}
	number["usageType"] = usage
	if kind, ok := body["type"].(string); ok {
		number["type"] = kind
	}
	writeJSON(w, http.StatusOK, number)
}

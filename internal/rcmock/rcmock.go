// Package rcmock is an in-memory stand-in for the RingCentral API, filled with invented data, for tests.
package rcmock

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const (
	prefixV1 = "/restapi/v1.0/account/~"
	prefixV2 = "/restapi/v2/accounts/~"
)

type object = map[string]any

// Request is one API call the mock received.
type Request struct {
	Method string
	Path   string
	Query  string
	Body   string
}

// Server is a fake RingCentral account.
type Server struct {
	*httptest.Server

	mu         sync.Mutex
	requests   []Request
	nextID     int
	extensions map[string]object
	queues     map[string]object
	members    map[string][]string
	menus      map[string]object
	roles      map[string]object
	rules      map[string]map[string]object
	hours      map[string]any
	denied     map[string]bool
	pageSize   int
	tokens     int
	routes     []route
	store      map[string]map[string]object
}

// New starts a mock account with a few users, a call queue, an IVR menu, sites, numbers and roles.
func New() *Server {
	s := &Server{
		nextID:     5000,
		extensions: map[string]object{},
		queues:     map[string]object{},
		members:    map[string][]string{},
		menus:      map[string]object{},
		roles:      map[string]object{},
		rules:      map[string]map[string]object{},
		hours:      map[string]any{},
		denied:     map[string]bool{},
		store:      map[string]map[string]object{},
	}
	user := func(id, number, first, last string) {
		s.extensions[id] = object{
			"id": num(id), "extensionNumber": number, "name": first + " " + last, "type": "User", "status": "Enabled",
			"hidden": false,
			"contact": object{
				"firstName": first, "lastName": last, "email": strings.ToLower(first) + "@example.com",
				"department": "Support", "jobTitle": "Agent",
			},
			"site": object{"id": "main-site", "name": "Main Site"},
		}
	}
	user("1001", "101", "Avery", "Stone")
	user("1002", "102", "Jordan", "Lake")
	user("1003", "103", "Riley", "Park")
	s.extensions["1003"]["status"] = "Disabled"
	s.extensions["2001"] = object{
		"id": num("2001"), "extensionNumber": "201", "name": "Support Queue", "type": "Department", "status": "Enabled",
		"contact": object{"firstName": "Support Queue", "email": "support@example.com"},
		"site":    object{"id": "main-site", "name": "Main Site"},
	}
	s.queues["2001"] = object{"editableMemberStatus": true, "alertTimer": float64(30)}
	s.members["2001"] = []string{"1001"}
	s.extensions["3001"] = object{
		"id": num("3001"), "extensionNumber": "301", "name": "Main Menu", "type": "IvrMenu", "status": "Enabled",
	}
	s.menus["3001"] = object{
		"id": "3001", "name": "Main Menu", "extensionNumber": "301", "site": object{"id": "main-site"},
		"prompt": object{"mode": "TextToSpeech", "text": "Thank you for calling.", "language": object{"id": "1033"}},
		"actions": []any{
			object{"input": "1", "action": "Connect", "extension": object{"id": "2001"}},
		},
	}
	s.roles["1"] = object{
		"id": "1", "displayName": "Super Admin", "description": "Full access", "custom": false, "scope": "Account",
		"siteCompatible": false, "permissions": []any{object{"id": "ReadCallLog"}, object{"id": "EditUserInfo"}},
	}
	s.roles["9001"] = object{
		"id": "9001", "displayName": "Front Desk", "description": "Reception staff", "custom": true, "scope": "Account",
		"siteCompatible": true, "permissions": []any{object{"id": "ReadCallLog"}},
	}
	s.hours["company"] = object{"weeklyRanges": object{"monday": []any{object{"from": "09:00", "to": "17:00"}}}}
	for _, register := range registrars {
		register(s)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func num(id string) json.Number { return json.Number(id) }

// Deny makes every call whose method and path start with the given values answer 403.
func (s *Server) Deny(method, pathPrefix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.denied[method+" "+pathPrefix] = true
}

// SetPageSize caps list pages so that paging is exercised.
func (s *Server) SetPageSize(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pageSize = n
}

// Requests returns the API calls received so far, without the token calls.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Find returns the received calls with the given method whose path ends with suffix.
func (s *Server) Find(method, suffix string) []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method == method && strings.HasSuffix(r.Path, suffix) {
			out = append(out, r)
		}
	}
	return out
}

// Writes returns every call that was not a GET.
func (s *Server) Writes() []Request {
	var out []Request
	for _, r := range s.Requests() {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

// Members returns the member ids of a call queue.
func (s *Server) Members(queueID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]string(nil), s.members[queueID]...)
	sort.Strings(out)
	return out
}

// HasExtension reports whether an extension with this id exists.
func (s *Server) HasExtension(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.extensions[id]
	return ok
}

// Extension returns a copy of the stored extension as JSON text.
func (s *Server) Extension(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.extensions[id])
	return string(b)
}

// Count returns how many roles, company rules and IVR menus exist.
func (s *Server) Count() (roles, companyRules, menus int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.roles), len(s.rules["company"]), len(s.menus)
}

func (s *Server) newID() string {
	s.nextID++
	return strconv.Itoa(s.nextID)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Rate-Limit-Group", "light")
	w.Header().Set("X-Rate-Limit-Limit", "50")
	w.Header().Set("X-Rate-Limit-Remaining", "49")
	w.Header().Set("X-Rate-Limit-Window", "60")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func apiError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, object{"errorCode": code, "message": msg, "errors": []any{object{"errorCode": code, "message": msg}}})
}

func notFound(w http.ResponseWriter) {
	apiError(w, http.StatusNotFound, "CMN-102", "Resource for parameter [id] is not found")
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	if r.URL.Path == "/restapi/oauth/token" {
		s.token(w, r, string(raw))
		return
	}
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(raw)})
	if r.Header.Get("Authorization") != "Bearer mock-token-"+strconv.Itoa(s.tokens) {
		apiError(w, http.StatusUnauthorized, "TokenInvalid", "Access token is not valid")
		return
	}
	for key := range s.denied {
		method, prefix, _ := strings.Cut(key, " ")
		if r.Method == method && strings.HasPrefix(r.URL.Path, prefix) {
			apiError(w, http.StatusForbidden, "CMN-408", "In order to call this API endpoint, user needs to have [Mock] permission for requested resource.")
			return
		}
	}
	body := object{}
	if len(raw) > 0 && !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := json.Unmarshal(raw, &body); err != nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "Request body is not valid JSON")
			return
		}
	}
	for _, rt := range s.routes {
		if r.Method != rt.method {
			continue
		}
		if m := rt.re.FindStringSubmatch(r.URL.Path); m != nil {
			rt.handle(s, w, r, m, body, raw)
			return
		}
	}
	switch {
	case strings.HasPrefix(r.URL.Path, prefixV2):
		s.routeV2(w, r)
	case strings.HasPrefix(r.URL.Path, prefixV1):
		s.routeV1(w, r, strings.TrimPrefix(r.URL.Path, prefixV1), body)
	default:
		notFound(w)
	}
}

func (s *Server) token(w http.ResponseWriter, r *http.Request, form string) {
	user, pass, ok := r.BasicAuth()
	if !ok || user == "" || pass == "" || !strings.Contains(form, "grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Ajwt-bearer") ||
		!strings.Contains(form, "assertion=") {
		writeJSON(w, http.StatusBadRequest, object{"error": "invalid_request", "error_description": "Bad token request"})
		return
	}
	if strings.Contains(form, "assertion=bad-jwt") {
		writeJSON(w, http.StatusBadRequest, object{"error": "invalid_grant", "error_description": "Invalid JWT"})
		return
	}
	s.tokens++
	writeJSON(w, http.StatusOK, object{"access_token": "mock-token-" + strconv.Itoa(s.tokens), "token_type": "bearer", "expires_in": 3600})
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, records []any) {
	total := len(records)
	out := object{"uri": s.URL + r.URL.Path}
	if s.pageSize > 0 {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		start := (page - 1) * s.pageSize
		end := min(start+s.pageSize, total)
		start = min(start, total)
		records = records[start:end]
		pages := (total + s.pageSize - 1) / s.pageSize
		out["paging"] = object{"page": page, "perPage": s.pageSize, "totalPages": pages, "totalElements": total}
		nav := object{}
		if page < pages {
			q := r.URL.Query()
			q.Set("page", strconv.Itoa(page+1))
			nav["nextPage"] = object{"uri": s.URL + r.URL.Path + "?" + q.Encode()}
		}
		out["navigation"] = nav
	}
	if records == nil {
		records = []any{}
	}
	out["records"] = records
	writeJSON(w, http.StatusOK, out)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *Server) routeV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.URL.Path != prefixV2+"/phone-numbers" {
		notFound(w)
		return
	}
	numbers := []object{
		{"id": "7001", "phoneNumber": "+15555550100", "type": "VoiceFax", "usageType": "MainCompanyNumber", "tollType": "Toll", "status": "Normal", "primary": true},
		{"id": "7002", "phoneNumber": "+15555550101", "type": "VoiceFax", "usageType": "DirectNumber", "tollType": "Toll", "status": "Normal",
			"label": "Avery direct", "extension": object{"id": "1001", "extensionNumber": "101"}},
		{"id": "7003", "phoneNumber": "+18005550102", "type": "VoiceOnly", "usageType": "CompanyNumber", "tollType": "TollFree", "status": "Normal"},
	}
	usage := r.URL.Query()["usageType"]
	toll := r.URL.Query().Get("tollType")
	var records []any
	for _, n := range numbers {
		if (len(usage) == 0 || contains(usage, fmt.Sprint(n["usageType"]))) && (toll == "" || toll == n["tollType"]) {
			records = append(records, n)
		}
	}
	s.list(w, r, records)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var (
	reExtension  = regexp.MustCompile(`^/extension/([^/]+)$`)
	reExtHours   = regexp.MustCompile(`^/extension/([^/]+)/business-hours$`)
	reExtRules   = regexp.MustCompile(`^/extension/([^/]+)/answering-rule$`)
	reExtRule    = regexp.MustCompile(`^/extension/([^/]+)/answering-rule/([^/]+)$`)
	reRule       = regexp.MustCompile(`^/answering-rule/([^/]+)$`)
	reQueue      = regexp.MustCompile(`^/call-queues/([^/]+)$`)
	reQueueUsers = regexp.MustCompile(`^/call-queues/([^/]+)/members$`)
	reQueueBulk  = regexp.MustCompile(`^/call-queues/([^/]+)/bulk-assign$`)
	reMenu       = regexp.MustCompile(`^/ivr-menus/([^/]+)$`)
	reRole       = regexp.MustCompile(`^/user-role/([^/]+)$`)
)

func (s *Server) routeV1(w http.ResponseWriter, r *http.Request, path string, body object) {
	get, post, put, del := r.Method == http.MethodGet, r.Method == http.MethodPost, r.Method == http.MethodPut, r.Method == http.MethodDelete
	var m []string
	match := func(re *regexp.Regexp) bool {
		m = re.FindStringSubmatch(path)
		return m != nil
	}
	switch {
	case path == "" && get:
		writeJSON(w, http.StatusOK, object{
			"id": num("400100200"), "mainNumber": "+15555550100", "status": "Confirmed", "setupWizardState": "Completed",
			"operator":    object{"id": num("1001"), "extensionNumber": "101"},
			"serviceInfo": object{"servicePlan": object{"id": "8801", "name": "RingEX Advanced"}, "brand": object{"id": "1210", "name": "RingCentral"}},
			"regionalSettings": object{
				"homeCountry": object{"id": "1", "name": "United States"}, "timezone": object{"id": "62", "name": "US/Eastern"},
				"language": object{"id": "1033", "localeCode": "en-US"},
			},
			"limits": object{"maxExtensionNumberLength": 6},
		})
	case path == "/service-info" && get:
		writeJSON(w, http.StatusOK, object{
			"servicePlanName": "RingEX Advanced",
			"servicePlan":     object{"id": "8801", "name": "RingEX Advanced", "edition": "Advanced"},
			"billingPlan":     object{"id": "8802", "name": "Monthly", "type": "Regular", "includedPhoneLines": 20},
			"brand":           object{"id": "1210", "name": "RingCentral"},
			"limits":          object{"meetingSize": 200, "maxMonitoredExtensionsPerUser": 100},
			"serviceFeatures": []any{object{"featureName": "SMS", "enabled": true}, object{"featureName": "HotDesking", "enabled": false}},
		})
	case path == "/sites" && get:
		s.list(w, r, []any{
			object{"id": "main-site", "name": "Main Site"},
			object{"id": "4001", "name": "Springfield Office", "extensionNumber": "40", "callerIdName": "SPRINGFIELD", "code": "SPR",
				"businessAddress":  object{"city": "Springfield", "state": "IL", "country": "United States"},
				"regionalSettings": object{"timezone": object{"id": "62", "name": "US/Eastern"}}},
		})
	case path == "/extension" && get:
		types, statuses := r.URL.Query()["type"], r.URL.Query()["status"]
		var records []any
		for _, id := range sortedKeys(s.extensions) {
			e := s.extensions[id]
			if (len(types) == 0 || contains(types, fmt.Sprint(e["type"]))) && (len(statuses) == 0 || contains(statuses, fmt.Sprint(e["status"]))) {
				records = append(records, e)
			}
		}
		s.list(w, r, records)
	case path == "/extension" && post:
		s.createExtension(w, body)
	case match(reExtension):
		s.extension(w, r, m[1], body)
	case match(reExtHours):
		s.businessHours(w, r, m[1], body)
	case path == "/business-hours":
		s.businessHours(w, r, "company", body)
	case match(reExtRules):
		s.ruleCollection(w, r, m[1], body)
	case match(reExtRule):
		s.rule(w, r, m[1], m[2], body)
	case path == "/answering-rule":
		s.ruleCollection(w, r, "company", body)
	case match(reRule):
		s.rule(w, r, "company", m[1], body)
	case path == "/call-queues" && get:
		var records []any
		for _, id := range sortedKeys(s.queues) {
			e := s.extensions[id]
			records = append(records, object{"id": id, "name": e["name"], "extensionNumber": e["extensionNumber"]})
		}
		s.list(w, r, records)
	case match(reQueue) && (get || put):
		s.queue(w, r, m[1], body)
	case match(reQueueUsers) && get:
		if _, ok := s.queues[m[1]]; !ok {
			notFound(w)
			return
		}
		var records []any
		for _, id := range s.members[m[1]] {
			records = append(records, object{"id": num(id), "extensionNumber": s.extensions[id]["extensionNumber"]})
		}
		s.list(w, r, records)
	case match(reQueueBulk) && post:
		s.bulkAssign(w, m[1], body)
	case path == "/ivr-menus" && get:
		var records []any
		for _, id := range sortedKeys(s.menus) {
			menu := s.menus[id]
			records = append(records, object{"id": id, "name": menu["name"], "extensionNumber": menu["extensionNumber"]})
		}
		s.list(w, r, records)
	case path == "/ivr-menus" && post:
		id := s.newID()
		body["id"] = id
		if body["extensionNumber"] == nil {
			body["extensionNumber"] = "3" + id[len(id)-2:]
		}
		if body["site"] == nil {
			body["site"] = object{"id": "main-site"}
		}
		s.menus[id] = body
		s.extensions[id] = object{"id": num(id), "name": body["name"], "extensionNumber": body["extensionNumber"], "type": "IvrMenu", "status": "Enabled"}
		writeJSON(w, http.StatusOK, body)
	case match(reMenu) && (get || put):
		menu, ok := s.menus[m[1]]
		if !ok {
			notFound(w)
			return
		}
		if put {
			merge(menu, body)
			s.extensions[m[1]]["name"] = menu["name"]
		}
		writeJSON(w, http.StatusOK, menu)
	case path == "/user-role" && get:
		custom := r.URL.Query().Get("custom")
		var records []any
		for _, id := range sortedKeys(s.roles) {
			if role := s.roles[id]; custom == "" || custom == fmt.Sprint(role["custom"]) {
				records = append(records, role)
			}
		}
		s.list(w, r, records)
	case path == "/user-role" && post:
		id := s.newID()
		body["id"], body["custom"], body["scope"] = id, true, "Account"
		if body["siteCompatible"] == nil {
			body["siteCompatible"] = false
		}
		s.roles[id] = body
		w.Header().Set("Location", s.URL+prefixV1+"/user-role/"+id)
		writeJSON(w, http.StatusOK, nil)
	case match(reRole):
		role, ok := s.roles[m[1]]
		switch {
		case !ok:
			notFound(w)
		case get:
			writeJSON(w, http.StatusOK, role)
		case put:
			merge(role, body)
			writeJSON(w, http.StatusOK, role)
		case del:
			delete(s.roles, m[1])
			writeJSON(w, http.StatusNoContent, nil)
		}
	default:
		notFound(w)
	}
}

func merge(dst, src object) {
	for k, v := range src {
		if k != "id" {
			dst[k] = v
		}
	}
}

func (s *Server) createExtension(w http.ResponseWriter, body object) {
	contact, _ := body["contact"].(object)
	if body["type"] != "Department" || contact == nil || contact["firstName"] == nil {
		apiError(w, http.StatusBadRequest, "CMN-101", "The mock only creates Department extensions with contact.firstName")
		return
	}
	id := s.newID()
	number, _ := body["extensionNumber"].(string)
	if number == "" {
		number = "2" + id[len(id)-2:]
	}
	ext := object{"id": num(id), "extensionNumber": number, "name": contact["firstName"], "type": "Department", "status": "NotActivated", "contact": contact}
	if site, ok := body["site"].(object); ok {
		ext["site"] = site
	} else {
		ext["site"] = object{"id": "main-site", "name": "Main Site"}
	}
	s.extensions[id] = ext
	s.queues[id] = object{}
	writeJSON(w, http.StatusOK, ext)
}

func (s *Server) extension(w http.ResponseWriter, r *http.Request, id string, body object) {
	ext, ok := s.extensions[id]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, ext)
	case http.MethodPut:
		for k, v := range body {
			if k == "contact" {
				contact, _ := ext["contact"].(object)
				if contact == nil {
					contact = object{}
				}
				if changes, ok := v.(object); ok {
					merge(contact, changes)
				}
				ext["contact"] = contact
				continue
			}
			if k != "id" {
				ext[k] = v
			}
		}
		if c, _ := ext["contact"].(object); c != nil && ext["type"] == "User" {
			ext["name"] = strings.TrimSpace(fmt.Sprint(c["firstName"]) + " " + fmt.Sprint(c["lastName"]))
		}
		writeJSON(w, http.StatusOK, ext)
	case http.MethodDelete:
		delete(s.extensions, id)
		delete(s.queues, id)
		delete(s.members, id)
		delete(s.menus, id)
		writeJSON(w, http.StatusNoContent, nil)
	default:
		notFound(w)
	}
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request, id string, body object) {
	settings, ok := s.queues[id]
	if !ok {
		notFound(w)
		return
	}
	ext := s.extensions[id]
	if r.Method == http.MethodPut {
		for k, v := range body {
			switch k {
			case "name":
				ext["name"] = v
				if contact, ok := ext["contact"].(object); ok {
					contact["firstName"] = v
				}
			case "extensionNumber":
				ext["extensionNumber"] = v
			case "id":
			default:
				settings[k] = v
			}
		}
	}
	out := object{"id": id, "name": ext["name"], "extensionNumber": ext["extensionNumber"], "status": ext["status"]}
	for k, v := range settings {
		out[k] = v
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) bulkAssign(w http.ResponseWriter, id string, body object) {
	if _, ok := s.queues[id]; !ok {
		notFound(w)
		return
	}
	current := map[string]bool{}
	for _, m := range s.members[id] {
		current[m] = true
	}
	for _, v := range asStrings(body["addedExtensionIds"]) {
		if s.extensions[v] == nil || s.extensions[v]["type"] != "User" {
			apiError(w, http.StatusBadRequest, "CMN-101", "Extension cannot be included into call queue")
			return
		}
		current[v] = true
	}
	for _, v := range asStrings(body["removedExtensionIds"]) {
		delete(current, v)
	}
	s.members[id] = sortedKeys(current)
	writeJSON(w, http.StatusNoContent, nil)
}

func asStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func (s *Server) businessHours(w http.ResponseWriter, r *http.Request, owner string, body object) {
	if owner != "company" && s.extensions[owner] == nil {
		notFound(w)
		return
	}
	switch r.Method {
	case http.MethodPut:
		s.hours[owner] = body["schedule"]
	case http.MethodGet:
	default:
		notFound(w)
		return
	}
	out := object{"uri": s.URL + r.URL.Path}
	if schedule, ok := s.hours[owner].(object); ok && len(schedule) > 0 {
		out["schedule"] = schedule
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) ruleCollection(w http.ResponseWriter, r *http.Request, owner string, body object) {
	if owner != "company" && s.extensions[owner] == nil {
		notFound(w)
		return
	}
	switch r.Method {
	case http.MethodGet:
		var records []any
		for _, id := range sortedKeys(s.rules[owner]) {
			rule := s.rules[owner][id]
			records = append(records, object{"id": id, "name": rule["name"], "type": rule["type"], "enabled": rule["enabled"]})
		}
		s.list(w, r, records)
	case http.MethodPost:
		if body["name"] == nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [name] value is invalid")
			return
		}
		id := s.newID()
		body["id"] = id
		if body["enabled"] == nil {
			body["enabled"] = true
		}
		if owner != "company" && body["screening"] == nil {
			body["screening"] = "Off"
		}
		if s.rules[owner] == nil {
			s.rules[owner] = map[string]object{}
		}
		s.rules[owner][id] = body
		writeJSON(w, http.StatusOK, body)
	default:
		notFound(w)
	}
}

func (s *Server) rule(w http.ResponseWriter, r *http.Request, owner, id string, body object) {
	rule, ok := s.rules[owner][id]
	if !ok {
		notFound(w)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, rule)
	case http.MethodPut:
		merge(rule, body)
		if schedule, ok := rule["schedule"].(object); ok && len(schedule) == 0 {
			delete(rule, "schedule")
		}
		writeJSON(w, http.StatusOK, rule)
	case http.MethodDelete:
		delete(s.rules[owner], id)
		writeJSON(w, http.StatusNoContent, nil)
	default:
		notFound(w)
	}
}

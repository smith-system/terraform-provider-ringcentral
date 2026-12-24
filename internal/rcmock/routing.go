package rcmock

import (
	"fmt"
	"net/http"
)

func init() { registrars = append(registrars, registerRouting) }

const builtinRule = "(business-hours-rule|after-hours-rule)"

func registerRouting(s *Server) {
	s.coll(ForwardingNumbers("1001"))["8001"] = object{"id": "8001", "phoneNumber": "+15555550150", "label": "Mobile", "type": "Mobile"}
	s.coll(ForwardingNumbers("1001"))["8002"] = object{"id": "8002", "phoneNumber": "+15555550151", "label": "Work", "type": "Work"}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		s.on(method, v1("/extension/([^/]+)/answering-rule/"+builtinRule), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
			s.builtinRule(w, r, m[1], m[2], body)
		})
		s.on(method, v1("/answering-rule/"+builtinRule), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
			s.builtinRule(w, r, "company", m[1], body)
		})
	}
	s.on(http.MethodGet, v1("/extension/([^/]+)/overflow-settings"), queueOverflow)
	s.on(http.MethodPut, v1("/extension/([^/]+)/overflow-settings"), queueOverflow)
	s.on(http.MethodGet, v1("/extension/([^/]+)/forwarding-number"), forwardingNumbers)
	s.on(http.MethodPost, v1("/extension/([^/]+)/forwarding-number"), forwardingNumbers)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		s.on(method, v1("/extension/([^/]+)/forwarding-number/([^/]+)"), forwardingNumber)
	}
}

// RulesCollection names the collection that holds the built-in answering rules of an extension or of "company".
func RulesCollection(owner string) string { return "rules/" + owner }

// ForwardingNumbers names the collection that holds the forwarding numbers of an extension.
func ForwardingNumbers(extension string) string { return "forwarding-numbers/" + extension }

// DropForwardingNumber removes a forwarding number behind the provider's back.
func (s *Server) DropForwardingNumber(extension, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.coll(ForwardingNumbers(extension)), id)
}

// OverflowCollection is the collection that holds call queue overflow settings by queue id.
const OverflowCollection = "overflow"

func greetingPreset(kind, id, name string) object {
	return object{"type": kind, "preset": object{"id": id, "name": name}}
}

// builtinRules returns the two built-in rules of an owner, seeding them on first use.
func (s *Server) builtinRules(owner string) map[string]object {
	rules := s.coll(RulesCollection(owner))
	if len(rules) > 0 {
		return rules
	}
	for name, kind := range map[string]string{"business-hours-rule": "BusinessHours", "after-hours-rule": "AfterHours"} {
		rule := object{"id": name, "type": kind, "enabled": true}
		switch {
		case owner == "company":
			rule["callHandlingAction"] = "Operator"
			rule["greetings"] = []any{greetingPreset("Company", "66401", "Default")}
		case s.queues[owner] != nil:
			rule["callHandlingAction"] = "AgentQueue"
			rule["queue"] = object{
				"transferMode": "Rotating", "agentTimeout": float64(20), "wrapUpTime": float64(15), "holdTime": float64(180),
				"maxCallers": float64(10), "maxCallersAction": "Voicemail", "holdTimeExpirationAction": "Voicemail",
				"holdAudioInterruptionMode": "Never", "transfer": []any{}, "unconditionalForwarding": []any{},
				"fixedOrderAgents": []any{},
			}
			rule["voicemail"] = object{"enabled": true, "recipient": object{"id": num(owner)}}
			rule["greetings"] = []any{
				greetingPreset("Introductory", "66301", "Default"), greetingPreset("HoldMusic", "66320", "Acoustic"),
				greetingPreset("Voicemail", "66310", "Default"),
			}
		default:
			rule["callHandlingAction"] = "ForwardCalls"
			rule["screening"] = "Off"
			rule["forwarding"] = object{
				"notifyMySoftPhones": true, "softPhonesRingCount": float64(1), "softPhonesAlwaysRing": true,
				"softPhonesPositionTop": true, "ringingMode": "Sequentially", "rules": []any{},
			}
			rule["voicemail"] = object{"enabled": true, "recipient": object{"id": num(owner)}}
			rule["greetings"] = []any{greetingPreset("Introductory", "66301", "None"), greetingPreset("Voicemail", "66310", "Default")}
		}
		rules[name] = rule
	}
	return rules
}

func (s *Server) builtinRule(w http.ResponseWriter, r *http.Request, owner, name string, body object) {
	if owner != "company" && s.extensions[owner] == nil {
		notFound(w)
		return
	}
	rule := s.builtinRules(owner)[name]
	inactive := r.URL.Query().Get("showInactiveNumbers") == "true"
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		if body["name"] != nil || body["callers"] != nil || body["calledNumbers"] != nil || body["schedule"] != nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "A built-in rule has no name, callers, called numbers or schedule")
			return
		}
		if msg := s.checkBuiltinRule(owner, body); msg != "" {
			apiError(w, http.StatusBadRequest, "CMN-101", msg)
			return
		}
		inactive = body["showInactiveNumbers"] == true
		mergeBuiltinRule(rule, body)
		settleQueueAudio(rule)
	default:
		apiError(w, http.StatusBadRequest, "CMN-101", "A built-in answering rule cannot be deleted")
		return
	}
	writeJSON(w, http.StatusOK, s.visibleRule(owner, rule, inactive))
}

// settleQueueAudio mirrors RingCentral, which reports the interruption period only while the mode uses it.
func settleQueueAudio(rule object) {
	queue, _ := rule["queue"].(object)
	switch {
	case queue == nil:
	case queue["holdAudioInterruptionMode"] == "Never":
		delete(queue, "holdAudioInterruptionPeriod")
	case queue["holdAudioInterruptionMode"] == "Periodically" && queue["holdAudioInterruptionPeriod"] == nil:
		queue["holdAudioInterruptionPeriod"] = float64(30)
	}
}

// checkBuiltinRule answers what is wrong with a rule body, or "", and turns on forwarding rules that do not say.
func (s *Server) checkBuiltinRule(owner string, body object) string {
	greetings, _ := body["greetings"].([]any)
	for _, g := range greetings {
		greeting, _ := g.(object)
		if (greeting["preset"] == nil) == (greeting["custom"] == nil) {
			return "A greeting needs either a preset or a custom greeting"
		}
	}
	forwarding, _ := body["forwarding"].(object)
	rules, _ := forwarding["rules"].([]any)
	for _, fr := range rules {
		group, _ := fr.(object)
		numbers, _ := group["forwardingNumbers"].([]any)
		if len(numbers) == 0 {
			return "A forwarding rule needs forwarding numbers"
		}
		if group["enabled"] == nil {
			group["enabled"] = true
		}
		for _, n := range numbers {
			number, _ := n.(object)
			if s.coll(ForwardingNumbers(owner))[fmt.Sprint(number["id"])] == nil {
				return "Forwarding number is not found"
			}
		}
	}
	return ""
}

// mergeBuiltinRule applies a rule update: settings blocks are merged key by key and greetings by type.
func mergeBuiltinRule(rule, body object) {
	for k, v := range body {
		switch current := rule[k].(type) {
		case object:
			if changes, ok := v.(object); ok {
				for name, value := range changes {
					current[name] = value
				}
				continue
			}
		case []any:
			if changes, ok := v.([]any); ok && k == "greetings" {
				rule[k] = mergeGreetings(current, changes)
				continue
			}
		}
		if k != "id" && k != "showInactiveNumbers" {
			rule[k] = v
		}
	}
}

func mergeGreetings(current, changes []any) []any {
	out := append([]any(nil), current...)
	for _, c := range changes {
		change, _ := c.(object)
		replaced := false
		for i, g := range out {
			if greeting, _ := g.(object); greeting["type"] == change["type"] {
				out[i], replaced = change, true
			}
		}
		if !replaced {
			out = append(out, change)
		}
	}
	return out
}

// visibleRule shows forwarding rules the way the API does, which depends on whether inactive numbers are asked for.
func (s *Server) visibleRule(owner string, rule object, inactive bool) object {
	forwarding, _ := rule["forwarding"].(object)
	rules, ok := forwarding["rules"].([]any)
	if !ok {
		return rule
	}
	shown := []any{}
	grouped := map[string]bool{}
	for _, fr := range rules {
		group, _ := fr.(object)
		for _, id := range routingIDs(group["forwardingNumbers"]) {
			grouped[id] = true
		}
		view := object{}
		for k, v := range group {
			view[k] = v
		}
		if group["enabled"] == false {
			if !inactive {
				continue
			}
			delete(view, "index")
		}
		if !inactive {
			delete(view, "enabled")
		}
		shown = append(shown, view)
	}
	for _, id := range sortedKeys(s.coll(ForwardingNumbers(owner))) {
		if inactive && !grouped[id] {
			shown = append(shown, object{"ringCount": 4, "enabled": false, "forwardingNumbers": []any{object{"id": id}}})
		}
	}
	out, forwardingView := object{}, object{}
	for k, v := range rule {
		out[k] = v
	}
	for k, v := range forwarding {
		forwardingView[k] = v
	}
	forwardingView["rules"] = shown
	out["forwarding"] = forwardingView
	return out
}

func queueOverflow(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
	if s.queues[m[1]] == nil {
		notFound(w)
		return
	}
	settings := s.coll(OverflowCollection)[m[1]]
	if settings == nil {
		settings = object{"enabled": false}
		s.coll(OverflowCollection)[m[1]] = settings
	}
	if r.Method == http.MethodPut {
		items := []any{}
		for _, id := range routingIDs(body["items"]) {
			if s.queues[id] == nil || id == m[1] {
				apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [items] value is invalid: "+id+" is not another call queue")
				return
			}
			queue := s.extensions[id]
			items = append(items, object{"id": id, "name": queue["name"], "extensionNumber": queue["extensionNumber"]})
		}
		if body["enabled"] != nil {
			settings["enabled"] = body["enabled"]
		}
		delete(settings, "items")
		if len(items) > 0 {
			settings["items"] = items
		}
	}
	writeJSON(w, http.StatusOK, settings)
}

func routingIDs(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		item, _ := x.(object)
		out = append(out, fmt.Sprint(item["id"]))
	}
	return out
}

// applyForwardingNumber copies the writable fields; a type other than Other also decides the label.
func applyForwardingNumber(number, body object) {
	for _, k := range []string{"phoneNumber", "label", "type"} {
		if body[k] != nil {
			number[k] = body[k]
		}
	}
	if kind := fmt.Sprint(number["type"]); kind != "Other" {
		number["label"] = kind
	}
}

func forwardingNumbers(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
	if s.extensions[m[1]] == nil {
		notFound(w)
		return
	}
	numbers := s.coll(ForwardingNumbers(m[1]))
	if r.Method == http.MethodGet {
		records := []any{}
		for _, id := range sortedKeys(numbers) {
			records = append(records, numbers[id])
		}
		s.list(w, r, records)
		return
	}
	if body["phoneNumber"] == nil {
		apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [phoneNumber] value is invalid")
		return
	}
	id := s.newID()
	number := object{"id": id, "type": "Other", "features": []any{"CallFlip", "CallForwarding"}}
	applyForwardingNumber(number, body)
	numbers[id] = number
	writeJSON(w, http.StatusOK, number)
}

func forwardingNumber(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
	numbers := s.coll(ForwardingNumbers(m[1]))
	number := numbers[m[2]]
	switch {
	case number == nil:
		notFound(w)
	case r.Method == http.MethodDelete:
		delete(numbers, m[2])
		writeJSON(w, http.StatusNoContent, nil)
	default:
		if r.Method == http.MethodPut {
			applyForwardingNumber(number, body)
		}
		writeJSON(w, http.StatusOK, number)
	}
}

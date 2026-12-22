package rcmock

import (
	"fmt"
	"net/http"
	"strings"
)

func init() { registrars = append(registrars, registerStructure) }

func registerStructure(s *Server) {
	structureSites(s)
	structureMonitoring(s)
	structurePaging(s)
	structureEmergency(s)
	structureCustomFields(s)
	structureTemplates(s)
	structureRecording(s)
}

// SetStored sets one top-level field of a stored object, for tests that need a state the API cannot be asked for.
func (s *Server) SetStored(collection, id, key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if obj, ok := s.store[collection][id]; ok {
		obj[key] = value
	}
}

func structureGet(name string) handler {
	return func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
		obj, ok := s.coll(name)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		writeJSON(w, http.StatusOK, obj)
	}
}

func structureDelete(name string) handler {
	return func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, _ object, _ []byte) {
		if _, ok := s.coll(name)[m[1]]; !ok {
			notFound(w)
			return
		}
		delete(s.coll(name), m[1])
		writeJSON(w, http.StatusNoContent, nil)
	}
}

func structureList(name string) handler {
	return func(s *Server, w http.ResponseWriter, r *http.Request, _ []string, _ object, _ []byte) {
		var records []any
		for _, id := range sortedKeys(s.coll(name)) {
			records = append(records, s.coll(name)[id])
		}
		s.list(w, r, records)
	}
}

// structureMerge copies src into dst, descending into nested objects that are not references.
func structureMerge(dst, src object) {
	for k, v := range src {
		child, isObject := v.(object)
		if current, ok := dst[k].(object); ok && isObject && child["id"] == nil {
			structureMerge(current, child)
			continue
		}
		dst[k] = v
	}
}

func structureObjects(v any) []object {
	list, _ := v.([]any)
	out := make([]object, 0, len(list))
	for _, x := range list {
		if obj, ok := x.(object); ok {
			out = append(out, obj)
		}
	}
	return out
}

// structureApply adds and removes ids in a stored id list and keeps it sorted.
func structureApply(current any, added, removed []string) []any {
	set := map[string]bool{}
	for _, id := range append(asStrings(current), added...) {
		set[id] = true
	}
	for _, id := range removed {
		delete(set, id)
	}
	out := []any{}
	for _, id := range sortedKeys(set) {
		out = append(out, id)
	}
	return out
}

func (s *Server) structureIsUser(id string) bool {
	ext := s.extensions[id]
	return ext != nil && ext["type"] == "User"
}

func structureSites(s *Server) {
	regional := func() object {
		return object{
			"homeCountry": object{"id": "1", "name": "United States"}, "timezone": object{"id": "62", "name": "US/Eastern"},
			"language": object{"id": "1033", "localeCode": "en-US"}, "greetingLanguage": object{"id": "1033", "localeCode": "en-US"},
			"formattingLocale": object{"id": "1033", "localeCode": "en-US"}, "timeFormat": "12h",
		}
	}
	s.coll("sites")["4001"] = object{
		"id": "4001", "name": "Springfield Office", "extensionNumber": "40", "callerIdName": "SPRINGFIELD", "code": "SPR",
		"email":            "springfield@example.com",
		"businessAddress":  object{"street": "100 Example Street", "city": "Springfield", "state": "IL", "zip": "62701", "country": "United States"},
		"regionalSettings": regional(),
		"operator":         object{"id": "1001", "extensionNumber": "101"},
	}
	s.on(http.MethodPost, v1("/sites"), func(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
		if body["name"] == nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [name] value is invalid")
			return
		}
		id := s.newID()
		site := object{"id": id, "extensionNumber": "4" + id[len(id)-2:], "regionalSettings": regional()}
		structureMerge(site, body)
		site["id"] = id
		s.coll("sites")[id] = site
		writeJSON(w, http.StatusOK, site)
	})
	s.on(http.MethodGet, v1("/sites/([^/]+)"), structureGet("sites"))
	s.on(http.MethodPut, v1("/sites/([^/]+)"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		site, ok := s.coll("sites")[m[1]]
		switch {
		case !ok:
			notFound(w)
		case body["name"] == nil:
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [name] value is invalid")
		default:
			structureMerge(site, body)
			site["id"] = m[1]
			writeJSON(w, http.StatusOK, site)
		}
	})
	s.on(http.MethodDelete, v1("/sites/([^/]+)"), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, raw []byte) {
		delete(s.coll("site-ivr"), m[1])
		structureDelete("sites")(s, w, r, m, body, raw)
	})
	ivr := func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, _ []byte) {
		if _, ok := s.coll("sites")[m[1]]; !ok {
			notFound(w)
			return
		}
		if r.Method == http.MethodPut {
			if top, ok := body["topMenu"].(object); ok {
				menu := s.menus[fmt.Sprint(top["id"])]
				if menu == nil {
					apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [topMenu.id] value is invalid")
					return
				}
				top["name"] = menu["name"]
			}
			s.coll("site-ivr")[m[1]] = body
		}
		settings := s.coll("site-ivr")[m[1]]
		if settings == nil {
			settings = object{"actions": []any{}}
		}
		writeJSON(w, http.StatusOK, settings)
	}
	s.on(http.MethodGet, v1("/sites/([^/]+)/ivr"), ivr)
	s.on(http.MethodPut, v1("/sites/([^/]+)/ivr"), ivr)
}

func structureMonitoring(s *Server) {
	const groups, members = "monitoring-groups", "monitoring-members"
	s.coll(groups)["9101"] = object{"id": "9101", "name": "Support Supervisors"}
	s.coll(members)["9101"] = object{"1001": []any{"Monitoring"}, "1002": []any{"Monitored"}}
	s.on(http.MethodGet, v1("/call-monitoring-groups"), structureList(groups))
	s.on(http.MethodPost, v1("/call-monitoring-groups"), func(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
		if name, _ := body["name"].(string); name == "" {
			apiError(w, http.StatusBadRequest, "CMN-101", "Value for group name is unacceptable")
			return
		}
		id := s.newID()
		s.coll(groups)[id] = object{"id": id, "name": body["name"]}
		s.coll(members)[id] = object{}
		writeJSON(w, http.StatusOK, s.coll(groups)[id])
	})
	s.on(http.MethodPut, v1("/call-monitoring-groups/([^/]+)"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		group, ok := s.coll(groups)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		group["name"] = body["name"]
		writeJSON(w, http.StatusOK, group)
	})
	s.on(http.MethodDelete, v1("/call-monitoring-groups/([^/]+)"), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, raw []byte) {
		delete(s.coll(members), m[1])
		structureDelete(groups)(s, w, r, m, body, raw)
	})
	s.on(http.MethodGet, v1("/call-monitoring-groups/([^/]+)/members"), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, _ object, _ []byte) {
		current, ok := s.coll(members)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		var records []any
		for _, id := range sortedKeys(current) {
			records = append(records, object{"id": id, "extensionNumber": s.extensions[id]["extensionNumber"], "permissions": current[id]})
		}
		s.list(w, r, records)
	})
	s.on(http.MethodPost, v1("/call-monitoring-groups/([^/]+)/bulk-assign"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		current, ok := s.coll(members)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		for _, key := range []string{"addedExtensions", "updatedExtensions"} {
			for _, e := range structureObjects(body[key]) {
				id := fmt.Sprint(e["id"])
				perms, _ := e["permissions"].([]any)
				_, isMember := current[id]
				if !s.structureIsUser(id) || len(perms) == 0 || isMember != (key == "updatedExtensions") {
					apiError(w, http.StatusBadRequest, "CMN-101", "Extension could not be a member of [call monitoring]")
					return
				}
				current[id] = perms
			}
		}
		for _, e := range structureObjects(body["removedExtensions"]) {
			delete(current, fmt.Sprint(e["id"]))
		}
		writeJSON(w, http.StatusNoContent, nil)
	})
}

func structurePaging(s *Server) {
	const groups = "paging-groups"
	devices := map[string]string{"8001": "Lobby Speaker", "8002": "Warehouse Speaker", "8003": "Dock Speaker"}
	s.coll(groups)["6001"] = object{"users": []any{"1003"}, "devices": []any{"8003"}}
	list := func(key string) handler {
		return func(s *Server, w http.ResponseWriter, r *http.Request, m []string, _ object, _ []byte) {
			group, ok := s.coll(groups)[m[1]]
			if !ok {
				notFound(w)
				return
			}
			var records []any
			for _, id := range asStrings(group[key]) {
				if key == "users" {
					records = append(records, object{"id": id, "extensionNumber": s.extensions[id]["extensionNumber"], "name": s.extensions[id]["name"]})
				} else {
					records = append(records, object{"id": id, "name": devices[id]})
				}
			}
			s.list(w, r, records)
		}
	}
	s.on(http.MethodGet, v1("/paging-only-groups/([^/]+)/users"), list("users"))
	s.on(http.MethodGet, v1("/paging-only-groups/([^/]+)/devices"), list("devices"))
	s.on(http.MethodPost, v1("/paging-only-groups/([^/]+)/bulk-assign"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		group, ok := s.coll(groups)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		for _, id := range asStrings(body["addedUserIds"]) {
			if !s.structureIsUser(id) {
				apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [addedUserIds] value is invalid")
				return
			}
		}
		for _, id := range asStrings(body["addedDeviceIds"]) {
			if devices[id] == "" {
				apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [addedDeviceIds] value is invalid")
				return
			}
		}
		group["users"] = structureApply(group["users"], asStrings(body["addedUserIds"]), asStrings(body["removedUserIds"]))
		group["devices"] = structureApply(group["devices"], asStrings(body["addedDeviceIds"]), asStrings(body["removedDeviceIds"]))
		writeJSON(w, http.StatusOK, object{})
	})
}

func structureEmergency(s *Server) {
	const name = "emergency-locations"
	s.coll(name)["5501"] = object{
		"id": "5501", "name": "Head Office", "addressStatus": "Valid", "usageStatus": "Active", "visibility": "Public",
		"address": object{"street": "100 EXAMPLE STREET", "city": "Springfield", "state": "IL", "zip": "62701", "country": "US", "customerName": "Example Company"},
		"site":    object{"id": "main-site", "name": "Main Site"},
	}
	store := func(w http.ResponseWriter, location, body object) {
		address, _ := body["address"].(object)
		if body["name"] == nil || address == nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [address] value is invalid")
			return
		}
		if street, ok := address["street"].(string); ok {
			address["street"] = strings.ToUpper(street)
		}
		merge(location, body)
		location["addressStatus"] = "Valid"
		answer := object{}
		merge(answer, location)
		answer["id"], answer["addressStatus"] = location["id"], "Provisioning"
		writeJSON(w, http.StatusOK, answer)
	}
	s.on(http.MethodGet, v1("/emergency-locations"), structureList(name))
	s.on(http.MethodPost, v1("/emergency-locations"), func(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
		id := s.newID()
		location := object{"id": id, "usageStatus": "Inactive", "visibility": "Public", "site": object{"id": "main-site", "name": "Main Site"}}
		store(w, location, body)
		if location["name"] != nil {
			s.coll(name)[id] = location
		}
	})
	s.on(http.MethodGet, v1("/emergency-locations/([^/]+)"), structureGet(name))
	s.on(http.MethodPut, v1("/emergency-locations/([^/]+)"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		location, ok := s.coll(name)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		store(w, location, body)
	})
	s.on(http.MethodDelete, v1("/emergency-locations/([^/]+)"), func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, raw []byte) {
		if location := s.coll(name)[m[1]]; location != nil && location["usageStatus"] == "Active" {
			writeJSON(w, http.StatusMultiStatus, object{"deletion": "Restricted", "reassignment": "Allowed", "emergencyLocations": []any{object{
				"id": m[1], "name": location["name"], "deletion": "Restricted",
				"errors": object{"errorCode": "ELS-105", "message": "Emergency location is in use"},
			}}})
			return
		}
		structureDelete(name)(s, w, r, m, body, raw)
	})
}

func structureCustomFields(s *Server) {
	const name = "custom-fields"
	s.coll(name)["7101"] = object{"id": "7101", "category": "User", "displayName": "Cost Centre"}
	s.on(http.MethodGet, v1("/custom-fields"), structureList(name))
	s.on(http.MethodPost, v1("/custom-fields"), func(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
		if body["displayName"] == nil || body["category"] != "User" {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [category] value is invalid")
			return
		}
		id := s.newID()
		s.coll(name)[id] = object{"id": id, "category": "User", "displayName": body["displayName"]}
		writeJSON(w, http.StatusOK, s.coll(name)[id])
	})
	s.on(http.MethodPut, v1("/custom-fields/([^/]+)"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		field, ok := s.coll(name)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		field["displayName"] = body["displayName"]
		writeJSON(w, http.StatusOK, field)
	})
	s.on(http.MethodDelete, v1("/custom-fields/([^/]+)"), structureDelete(name))
}

func structureTemplates(s *Server) {
	const name = "message-templates"
	s.coll(name)["7201"] = object{
		"id": "7201", "displayName": "Office closed", "scope": "Company",
		"body": object{"text": "Our office is closed today. We will reply on the next working day."},
		"site": object{"id": "main-site", "name": "Main Site"},
	}
	valid := func(w http.ResponseWriter, body object) bool {
		text, _ := body["body"].(object)
		if body["displayName"] == nil || text == nil || text["text"] == nil {
			apiError(w, http.StatusBadRequest, "CMN-101", "Parameter [displayName] value is invalid")
			return false
		}
		return true
	}
	s.on(http.MethodGet, v1("/message-store-templates"), structureList(name))
	s.on(http.MethodPost, v1("/message-store-templates"), func(s *Server, w http.ResponseWriter, _ *http.Request, _ []string, body object, _ []byte) {
		if !valid(w, body) {
			return
		}
		id := s.newID()
		template := object{"id": id, "scope": "Company", "site": object{"id": "main-site", "name": "Main Site"}}
		merge(template, body)
		s.coll(name)[id] = template
		writeJSON(w, http.StatusCreated, template)
	})
	s.on(http.MethodGet, v1("/message-store-templates/([^/]+)"), structureGet(name))
	s.on(http.MethodPut, v1("/message-store-templates/([^/]+)"), func(s *Server, w http.ResponseWriter, _ *http.Request, m []string, body object, _ []byte) {
		template, ok := s.coll(name)[m[1]]
		if !ok {
			notFound(w)
			return
		}
		if valid(w, body) {
			merge(template, body)
			writeJSON(w, http.StatusOK, template)
		}
	})
	s.on(http.MethodDelete, v1("/message-store-templates/([^/]+)"), structureDelete(name))
}

func structureRecording(s *Server) {
	s.coll("call-recording")["account"] = object{
		"onDemand": object{"enabled": true, "retentionPeriod": 90},
		"automatic": object{
			"enabled": false, "outboundCallTones": false, "outboundCallAnnouncement": false, "allowMute": false,
			"extensionCount": 0, "retentionPeriod": 90, "maxNumberLimit": 100000,
		},
		"greetings": []any{object{"type": "StartRecording", "mode": "Default"}, object{"type": "AutomaticRecording", "mode": "Default"}},
	}
	settings := func(s *Server, w http.ResponseWriter, r *http.Request, _ []string, body object, _ []byte) {
		stored := s.coll("call-recording")["account"]
		if r.Method == http.MethodPut {
			structureMerge(stored, body)
		}
		writeJSON(w, http.StatusOK, stored)
	}
	s.on(http.MethodGet, v1("/call-recording"), settings)
	s.on(http.MethodPut, v1("/call-recording"), settings)
}

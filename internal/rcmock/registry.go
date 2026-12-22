package rcmock

import (
	"encoding/json"
	"net/http"
	"regexp"
)

// handler serves one extra route; m holds the regexp submatches of the URL path.
type handler func(s *Server, w http.ResponseWriter, r *http.Request, m []string, body object, raw []byte)

type route struct {
	method string
	re     *regexp.Regexp
	handle handler
}

// registrars are run by New; feature files append to it from init.
var registrars []func(*Server)

// v1 turns a path below the account, such as "/sites/([^/]+)", into a full anchored pattern.
func v1(pattern string) string { return "^" + regexp.QuoteMeta(prefixV1) + pattern + "$" }

// v2 does the same for the v2 account path.
func v2(pattern string) string { return "^" + regexp.QuoteMeta(prefixV2) + pattern + "$" }

// on adds a route that is tried before the built-in ones.
func (s *Server) on(method, pattern string, h handler) {
	s.routes = append(s.routes, route{method: method, re: regexp.MustCompile(pattern), handle: h})
}

// coll returns the named collection of stored objects, creating it when needed.
func (s *Server) coll(name string) map[string]object {
	if s.store[name] == nil {
		s.store[name] = map[string]object{}
	}
	return s.store[name]
}

// Object returns one stored object of a collection as JSON text, or "" when it does not exist.
func (s *Server) Object(collection, id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.store[collection][id]
	if !ok {
		return ""
	}
	b, _ := json.Marshal(obj)
	return string(b)
}

// Len returns how many objects a collection holds.
func (s *Server) Len(collection string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.store[collection])
}

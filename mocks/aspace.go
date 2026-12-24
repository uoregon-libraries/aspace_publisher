package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ArchivesSpace answers a create or an update the same way, with a 200. See
// modified_response in its backend/app/lib/rest.rb.

const aspacePrefix = "/aspace/"

// The kinds of records the app creates and updates. Others are blocked.
var (
	aspaceCreates = map[string]bool{"digital_objects": true, "events": true}
	aspaceUpdates = map[string]bool{"resources": true, "archival_objects": true, "top_containers": true, "digital_objects": true}
)

var number = regexp.MustCompile(`^[0-9]+$`)

func (s *Server) aspaceRoutes() {
	s.mux.HandleFunc("GET /aspace/{path...}", s.read(s.aspaceGet))
	s.mux.HandleFunc("POST /aspace/users/{user}/login", s.safe(s.aspaceLogin))
	s.mux.HandleFunc("POST /aspace/repositories/{repo}/{type}", func(w http.ResponseWriter, r *http.Request) {
		if !aspaceCreates[r.PathValue("type")] {
			s.blocked(w, r)
			return
		}
		s.write("ArchivesSpace", s.aspaceCreate)(w, r)
	})
	s.mux.HandleFunc("POST /aspace/repositories/{repo}/{type}/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !aspaceUpdates[r.PathValue("type")] || !number.MatchString(r.PathValue("id")) {
			s.blocked(w, r)
			return
		}
		s.write("ArchivesSpace", s.aspaceUpdate)(w, r)
	})
}

func (s *Server) aspaceLogin(r *http.Request, body []byte) reply {
	return s.upstream.post(r.Context(), aspaceLogin, r.PathValue("user"), pick(r.Header, "Content-Type", "Accept"), body)
}

func (s *Server) aspaceGet(r *http.Request) reply {
	s.mu.RLock()
	doc, ok := s.state.aspace[strings.TrimPrefix(r.URL.Path, aspacePrefix)]
	s.mu.RUnlock()
	if ok {
		return jsonReply(http.StatusOK, doc)
	}
	return s.upstream.get(r.Context(), target(r, s.cfg.AspaceURL, aspacePrefix), pick(r.Header, "X-ArchivesSpace-Session", "Accept"))
}

func (s *Server) aspaceCreate(r *http.Request, body []byte) reply {
	doc, err := parseObject(body)
	if err != nil {
		return aspaceError(http.StatusBadRequest, "Had some trouble parsing your request: "+err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Far above any real ID
	id := 900000000 + s.state.next()
	path := fmt.Sprintf("repositories/%s/%s/%d", r.PathValue("repo"), r.PathValue("type"), id)
	doc["uri"] = "/" + path
	doc["lock_version"] = 0
	doc["create_time"] = aspaceNow()
	s.state.aspace[path] = doc
	return aspaceModified("Created", id, 0, path)
}

// aspaceUpdate replaces a whole record, as ArchivesSpace does. The real record
// is fetched first so that updating one that's missing, or that somebody else
// has changed, or with an expired session, fails the way it really would.
func (s *Server) aspaceUpdate(r *http.Request, body []byte) reply {
	doc, err := parseObject(body)
	if err != nil {
		return aspaceError(http.StatusBadRequest, "Had some trouble parsing your request: "+err.Error())
	}
	rep := s.aspaceGet(r)
	if !rep.ok() {
		return rep
	}
	current, err := parseObject(rep.body)
	if err != nil {
		return unreachable(fmt.Errorf("the current record isn't JSON: %w", err))
	}

	if doc["lock_version"] == nil {
		return aspaceError(http.StatusConflict, "You must provide a lock_version in your request")
	}
	if fmt.Sprint(doc["lock_version"]) != fmt.Sprint(current["lock_version"]) {
		return aspaceError(http.StatusConflict, "The record you tried to update has been modified since you fetched it.")
	}
	version, err := strconv.Atoi(fmt.Sprint(current["lock_version"]))
	if err != nil {
		return unreachable(fmt.Errorf("the current record has a bad lock_version: %w", err))
	}
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		return aspaceError(http.StatusBadRequest, map[string]any{"id": []string{"Wanted type Integer"}})
	}

	// ArchivesSpace sets these itself, whatever was sent
	for _, key := range []string{"uri", "created_by", "create_time"} {
		if v, ok := current[key]; ok {
			doc[key] = v
		}
	}
	doc["lock_version"] = version + 1
	doc["system_mtime"] = aspaceNow()
	doc["user_mtime"] = doc["system_mtime"]

	path := strings.TrimPrefix(r.URL.Path, aspacePrefix)
	s.mu.Lock()
	s.state.aspace[path] = doc
	s.mu.Unlock()
	return aspaceModified("Updated", id, version+1, path)
}

func aspaceModified(status string, id, version int, path string) reply {
	return jsonReply(http.StatusOK, struct {
		Status      string   `json:"status"`
		ID          int      `json:"id"`
		LockVersion int      `json:"lock_version"`
		Stale       bool     `json:"stale"`
		URI         string   `json:"uri"`
		Warnings    []string `json:"warnings"`
	}{status, id, version, true, "/" + path, []string{}})
}

func aspaceError(status int, message any) reply {
	return jsonReply(status, map[string]any{"error": message})
}

func aspaceNow() string { return time.Now().UTC().Format(time.RFC3339) }

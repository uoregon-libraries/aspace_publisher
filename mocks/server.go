package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
)

// maxBody is comfortably over Archives West's 8 MB limit, the largest upload
// any of the services take
const maxBody = 64 << 20

// Server answers for all of the outside services. The first part of the path
// says which one a request is for.
type Server struct {
	cfg      Config
	upstream *upstream
	journal  *Journal
	mux      *http.ServeMux

	// Handles one write at a time, start to finish. Writes look things up in the
	// real services partway through, and mu isn't held during that.
	writeMu sync.Mutex

	mu    sync.RWMutex
	state state
}

// state is everything written since startup. It's only kept in memory, so a
// restart is a clean slate. Once a record is in here it's only ever replaced,
// never changed, so it's safe to read one after letting go of the lock.
type state struct {
	seq int

	aspace map[string]map[string]any // by path, e.g. repositories/2/resources/1

	bibs     map[string]*almaBib     // by MMS ID
	holdings map[string]*almaHolding // by holding ID
	items    map[string]*almaItem    // by item PID
	jobs     map[string]*almaJob     // by job instance ID

	// Real bibs and holdings that have already been looked up, to save asking
	// about the same parent for every item
	knownReal map[string]bool

	oclc         map[string][]byte // by OCLC number
	oclcHoldings map[string]bool   // by OCLC number

	arks map[string]string // ARK to uploaded file name
}

// NewServer sets up every route the mocks know about
func NewServer(cfg Config) *Server {
	s := &Server{
		cfg:      cfg,
		upstream: newUpstream(cfg),
		journal:  &Journal{},
		mux:      http.NewServeMux(),
		state: state{
			aspace:       map[string]map[string]any{},
			bibs:         map[string]*almaBib{},
			holdings:     map[string]*almaHolding{},
			items:        map[string]*almaItem{},
			jobs:         map[string]*almaJob{},
			knownReal:    map[string]bool{},
			oclc:         map[string][]byte{},
			oclcHoldings: map[string]bool{},
			arks:         map[string]string{},
		},
	}
	s.aspaceRoutes()
	s.almaRoutes()
	s.oclcRoutes()
	s.awestRoutes()
	s.mux.HandleFunc("/", s.blocked)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// ServeMux can't match part of a path segment, and "ark:80444" is one segment
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/ark:") {
		s.read(s.ark)(w, r)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// reply is a whole response, from either the mocks or a real service
type reply struct {
	status int
	ctype  string
	body   []byte
	cookie *http.Cookie
}

func (rep reply) ok() bool { return rep.status == http.StatusOK }

func (rep reply) send(w http.ResponseWriter) {
	if rep.cookie != nil {
		http.SetCookie(w, rep.cookie)
	}
	if rep.ctype != "" {
		w.Header().Set("Content-Type", rep.ctype)
	}
	w.WriteHeader(rep.status)
	w.Write(rep.body)
}

func jsonReply(status int, v any) reply {
	return reply{status: status, ctype: "application/json", body: marshalJSON(v)}
}

// marshalJSON leaves <, > and & alone, unlike json.Marshal
func marshalJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// Everything we encode came from a JSON decoder or a literal
		panic(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

// parseObject reads a JSON object, keeping numbers exactly as they were written
func parseObject(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("not a JSON object")
	}
	return m, nil
}

// object gets a nested object, adding it if it isn't there
func object(m map[string]any, key string) map[string]any {
	if sub, ok := m[key].(map[string]any); ok {
		return sub
	}
	sub := map[string]any{}
	m[key] = sub
	return sub
}

// read wraps a handler that doesn't change anything
func (s *Server) read(fn func(*http.Request) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rep := fn(r)
		log.Printf("read     %s %s: %d", r.Method, redactURL(r.URL), rep.status)
		rep.send(w)
	}
}

// safe wraps a POST that has to reach the real service. These aren't added to
// the journal: they don't change anything, and logins have passwords in them.
func (s *Server) safe(fn func(*http.Request, []byte) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r)
		if !ok {
			return
		}
		rep := fn(r, body)
		log.Printf("safe     %s %s: %d", r.Method, redactURL(r.URL), rep.status)
		rep.send(w)
	}
}

// write wraps a handler that stands in for a real service's write
func (s *Server) write(service string, fn func(*http.Request, []byte) reply) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readBody(w, r)
		if !ok {
			return
		}
		s.writeMu.Lock()
		rep := fn(r, body)
		s.journal.add(service, r, body, rep)
		s.writeMu.Unlock()
		log.Printf("MOCKED   %s %s: %d", r.Method, redactURL(r.URL), rep.status)
		rep.send(w)
	}
}

// blocked catches everything that doesn't have a route. A write we've never
// heard of must not be passed along just because nobody has mocked it yet.
func (s *Server) blocked(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	rep := reply{
		status: http.StatusNotImplemented,
		ctype:  "text/plain; charset=utf-8",
		body: fmt.Appendf(nil, "mocks: blocked %s %s. It isn't a known read or a mocked write, so nothing was sent. See docs/mocks.md.\n",
			r.Method, r.URL.Path),
	}
	s.journal.add("BLOCKED", r, body, rep)
	log.Printf("BLOCKED  %s %s", r.Method, redactURL(r.URL))
	rep.send(w)
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "mocks: could not read the request: "+err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

// next is a number that hasn't been used for any other made-up ID. The caller
// must hold mu.
func (st *state) next() int {
	st.seq++
	return st.seq
}

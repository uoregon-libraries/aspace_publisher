package main

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// WorldCat Metadata API 2.0. The spec is behind
// https://developer.api.oclc.org/wc-metadata-v2, and every success is a 200.

const oclcPrefix = "/worldcat/"

var oclcValidationLevel = regexp.MustCompile(`^validate(Full|Add|Replace)$`)

func (s *Server) oclcRoutes() {
	s.mux.HandleFunc("POST /oclc-token", s.safe(s.oclcToken))
	s.mux.HandleFunc("GET /worldcat/{path...}", s.read(s.oclcGet))
	s.mux.HandleFunc("GET /worldcat/manage/bibs/{number}", s.read(s.oclcGetBib))
	s.mux.HandleFunc("POST /worldcat/manage/bibs/validate/{level}", func(w http.ResponseWriter, r *http.Request) {
		if !oclcValidationLevel.MatchString(r.PathValue("level")) {
			s.blocked(w, r)
			return
		}
		s.safe(s.oclcValidate)(w, r)
	})
	s.mux.HandleFunc("POST /worldcat/manage/bibs", s.write("OCLC", s.oclcCreate))
	s.mux.HandleFunc("PUT /worldcat/manage/bibs/{number}", s.write("OCLC", s.oclcReplace))
	s.mux.HandleFunc("POST /worldcat/manage/institution/holdings/{number}/set", s.write("OCLC", s.oclcSetHolding))
}

func (s *Server) oclcToken(r *http.Request, _ []byte) reply {
	req := http.Request{Header: http.Header{}}
	req.SetBasicAuth(s.cfg.OclcName, s.cfg.OclcPass)
	return s.upstream.post(r.Context(), oclcToken, "", req.Header, nil)
}

func (s *Server) oclcGet(r *http.Request) reply {
	return s.upstream.get(r.Context(), target(r, s.cfg.OclcURL, oclcPrefix), pick(r.Header, "Authorization", "Accept"))
}

func (s *Server) oclcGetBib(r *http.Request) reply {
	s.mu.RLock()
	rec, ok := s.state.oclc[r.PathValue("number")]
	s.mu.RUnlock()
	if ok {
		return marcReply(rec)
	}
	return s.oclcGet(r)
}

func (s *Server) oclcValidate(r *http.Request, body []byte) reply {
	return s.upstream.post(r.Context(), oclcValidate, r.PathValue("level"), pick(r.Header, "Authorization", "Accept", "Content-Type"), body)
}

func (s *Server) oclcCreate(r *http.Request, body []byte) reply {
	if rep, ok := oclcCheck(r); !ok {
		return rep
	}
	rec, rep, ok := oclcParse(body)
	if !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Real ones are still well under 2 billion
	return s.oclcSave(rec, fmt.Sprintf("99%08d", s.state.next()))
}

// oclcReplace doesn't check for a real record first: the spec says that putting
// one that doesn't exist creates it
func (s *Server) oclcReplace(r *http.Request, body []byte) reply {
	if rep, ok := oclcCheck(r); !ok {
		return rep
	}
	num := r.PathValue("number")
	if !number.MatchString(num) {
		return oclcError("The OCLC number isn't numeric.")
	}
	rec, rep, ok := oclcParse(body)
	if !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oclcSave(rec, num)
}

// oclcSave stores a record under its OCLC number, and adds the fields that
// WorldCat controls. The caller must hold mu.
func (s *Server) oclcSave(rec marcRecord, num string) reply {
	rec.setControl("005", time.Now().UTC().Format("20060102150405.0"))
	rec.setControl("003", "OCoLC")
	rec.setControl("001", oclcPrefixed(num))
	rec.setOCLC035(num)
	data, err := xml.Marshal(rec)
	if err != nil {
		return oclcError(err.Error())
	}
	s.state.oclc[num] = data
	return marcReply(data)
}

// oclcPrefixed adds the prefix that goes with the length of the number
func oclcPrefixed(num string) string {
	switch n := len(num); {
	case n <= 8:
		return "ocm" + strings.Repeat("0", 8-n) + num
	case n == 9:
		return "ocn" + num
	default:
		return "on" + num
	}
}

func (s *Server) oclcSetHolding(r *http.Request, _ []byte) reply {
	if rep, ok := oclcCheck(r); !ok {
		return rep
	}
	num := r.PathValue("number")
	if !number.MatchString(num) {
		return oclcError("The OCLC number isn't numeric.")
	}
	s.mu.Lock()
	already := s.state.oclcHoldings[num]
	s.state.oclcHoldings[num] = true
	s.mu.Unlock()

	message := "Set Holding Succeeded."
	if already {
		message = "WorldCat Holding already set."
	}
	return jsonReply(http.StatusOK, struct {
		ControlNumber          string `json:"controlNumber"`
		RequestedControlNumber string `json:"requestedControlNumber"`
		InstitutionCode        string `json:"institutionCode"`
		InstitutionSymbol      string `json:"institutionSymbol"`
		Success                bool   `json:"success"`
		Message                string `json:"message"`
		Action                 string `json:"action"`
	}{num, num, "0", "MOCK", !already, message, "Set Holdings"})
}

// oclcCheck catches a missing token. The app can end up with a blank one if its
// OCLC credentials are wrong.
func oclcCheck(r *http.Request) (reply, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer")
	if !ok || strings.TrimSpace(token) == "" {
		return jsonReply(http.StatusUnauthorized, map[string]string{"message": "Unauthorized"}), false
	}
	return reply{}, true
}

func oclcParse(body []byte) (marcRecord, reply, bool) {
	rec, err := parseMARC(body)
	if err != nil {
		return rec, jsonReply(http.StatusBadRequest, map[string]string{
			"type":   "BAD_REQUEST",
			"title":  "Unable to crosswalk the record.",
			"detail": "The record has parsing errors.",
		}), false
	}
	return rec, reply{}, true
}

func oclcError(detail string) reply {
	return jsonReply(http.StatusBadRequest, map[string]string{"type": "BAD_REQUEST", "title": "Bad request.", "detail": detail})
}

func marcReply(rec []byte) reply {
	return reply{status: http.StatusOK, ctype: "application/marcxml+xml", body: rec}
}

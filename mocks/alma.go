package main

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Alma's formats and error codes are from its OpenAPI specs:
// https://developers.exlibrisgroup.com/alma/apis/bibs/ and .../conf/. Every
// success is a 200, and mistakes in a request are a 400.

const almaPrefix = "/almaws/v1/"

type almaBib struct {
	XMLName          xml.Name `xml:"bib"`
	MMSID            string   `xml:"mms_id,omitempty"`
	Title            string   `xml:"title,omitempty"`
	SuppressPublish  string   `xml:"suppress_from_publishing,omitempty"`
	SuppressExternal string   `xml:"suppress_from_external_search,omitempty"`
	Record           *rawXML  `xml:"record"`

	// created is false if this is a change to a real bib
	created bool
}

type almaHolding struct {
	XMLName         xml.Name `xml:"holding"`
	ID              string   `xml:"holding_id,omitempty"`
	SuppressPublish string   `xml:"suppress_from_publishing,omitempty"`
	Record          *rawXML  `xml:"record"`

	mms     string
	created bool
}

// rawXML keeps an element's contents exactly as they were sent
type rawXML struct {
	Inner string `xml:",innerxml"`
}

func (x *rawXML) get(tag, code string) string {
	rec, err := parseMARC([]byte("<record>" + x.Inner + "</record>"))
	if err != nil {
		return ""
	}
	return rec.get(tag, code)
}

type almaItem struct {
	pid, mms, holding string
	doc               map[string]any
	created           bool
}

func (i *almaItem) barcode() string {
	b, _ := object(i.doc, "item_data")["barcode"].(string)
	return b
}

type almaJob struct {
	id, instance string
	at           time.Time
}

func (s *Server) almaRoutes() {
	get := func(path string, fn func(*http.Request) reply) {
		s.mux.HandleFunc("GET /almaws/v1/"+path, s.read(fn))
	}
	get("{path...}", s.almaGet)
	get("bibs", s.almaFindBib)
	get("bibs/{mms}", s.almaGetBib)
	get("bibs/{mms}/holdings/{holding}", s.almaGetHolding)
	get("bibs/{mms}/holdings/{holding}/items", s.almaListItems)
	get("bibs/{mms}/holdings/{holding}/items/{pid}", s.almaGetItem)
	get("items", s.almaFindItem)
	get("conf/jobs/{job}/instances/{instance}", s.almaGetJob)

	write := func(method, path string, fn func(*http.Request, []byte) reply) {
		s.mux.HandleFunc(method+" /almaws/v1/"+path, s.write("Alma", fn))
	}
	write("POST", "bibs", s.almaCreateBib)
	write("PUT", "bibs/{mms}", s.almaUpdateBib)
	write("POST", "bibs/{mms}/holdings", s.almaCreateHolding)
	write("PUT", "bibs/{mms}/holdings/{holding}", s.almaUpdateHolding)
	write("POST", "bibs/{mms}/holdings/{holding}/items", s.almaCreateItem)
	write("PUT", "bibs/{mms}/holdings/{holding}/items/{pid}", s.almaUpdateItem)
	write("POST", "conf/sets/{set}", s.almaUpdateSet)
	write("POST", "conf/jobs/{job}", s.almaRunJob)
}

// almaGet passes a read along, with the real API key in place of the app's
func (s *Server) almaGet(r *http.Request) reply {
	return s.almaFetch(r, strings.TrimPrefix(r.URL.EscapedPath(), almaPrefix), r.URL.Query(), r.Header.Get("Accept"))
}

func (s *Server) almaFetch(r *http.Request, path string, q url.Values, accept string) reply {
	q.Set("apikey", s.cfg.AlmaKey)
	header := http.Header{}
	if accept != "" {
		header.Set("Accept", accept)
	}
	return s.upstream.get(r.Context(), join(s.cfg.AlmaURL, path)+"?"+q.Encode(), header)
}

// almaID makes an ID that looks like Alma's, which start with 99 for a bib, 22
// for a holding, and 23 for an item. Real ones end with a code for the
// institution, and ours end with zeros. The caller must hold mu.
func (s *Server) almaID(kind string) string {
	return fmt.Sprintf("%s%011d0000", kind, s.state.next())
}

// ---- Bibs

func (s *Server) almaGetBib(r *http.Request) reply {
	if bib := s.savedBib(r.PathValue("mms")); bib != nil {
		return xmlReply(bib)
	}
	return s.almaGet(r)
}

func (s *Server) savedBib(mms string) *almaBib {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.bibs[mms]
}

// almaFindBib is GET /bibs, which the app only uses to look up a bib by one of
// its holdings.
//
// The spec says this returns a <bibs> list, and the app only understands a
// single <bib>. Bibs we've mocked are sent the way the app wants them. Others
// come from Alma, so they show what it really does.
func (s *Server) almaFindBib(r *http.Request) reply {
	id := r.URL.Query().Get("holdings_id")
	s.mu.RLock()
	var mms string
	if h := s.state.holdings[id]; h != nil {
		mms = h.mms
	}
	bib := s.state.bibs[mms]
	s.mu.RUnlock()

	switch {
	case bib != nil:
		return xmlReply(bib)
	case mms != "":
		return s.almaFetch(r, "bibs/"+url.PathEscape(mms), url.Values{}, "application/xml")
	}

	rep := s.almaGet(r)
	var real almaBib
	if rep.ok() && xml.Unmarshal(rep.body, &real) == nil {
		if bib := s.savedBib(real.MMSID); bib != nil {
			return xmlReply(bib)
		}
	}
	return rep
}

// almaHasBib makes sure there's a bib to write to. If there isn't, the reply is
// Alma's own error.
func (s *Server) almaHasBib(r *http.Request) (reply, bool) {
	mms := r.PathValue("mms")
	return s.almaHas(r, "bibs/"+url.PathEscape(mms), s.savedBib(mms) != nil)
}

func (s *Server) almaHasHolding(r *http.Request) (reply, bool) {
	mms, id := r.PathValue("mms"), r.PathValue("holding")
	return s.almaHas(r, "bibs/"+url.PathEscape(mms)+"/holdings/"+url.PathEscape(id), s.savedHolding(mms, id) != nil)
}

func (s *Server) almaHas(r *http.Request, path string, saved bool) (reply, bool) {
	s.mu.RLock()
	known := saved || s.state.knownReal[path]
	s.mu.RUnlock()
	if known {
		return reply{}, true
	}
	rep := s.almaFetch(r, path, url.Values{}, r.Header.Get("Accept"))
	if !rep.ok() {
		return rep, false
	}
	s.mu.Lock()
	s.state.knownReal[path] = true
	s.mu.Unlock()
	return reply{}, true
}

func (s *Server) almaCreateBib(r *http.Request, body []byte) reply {
	bib, rep, ok := parseBib(r, body)
	if !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	bib.MMSID = s.almaID("99")
	bib.created = true
	s.state.bibs[bib.MMSID] = bib
	return xmlReply(bib)
}

func (s *Server) almaUpdateBib(r *http.Request, body []byte) reply {
	bib, rep, ok := parseBib(r, body)
	if !ok {
		return rep
	}
	if rep, ok := s.almaHasBib(r); !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	bib.MMSID = r.PathValue("mms")
	if old := s.state.bibs[bib.MMSID]; old != nil {
		bib.created = old.created
	}
	s.state.bibs[bib.MMSID] = bib
	return xmlReply(bib)
}

func parseBib(r *http.Request, body []byte) (*almaBib, reply, bool) {
	if isJSON(r) {
		return nil, almaError(r, "60105", "JSON is not supported for this API."), false
	}
	bib := &almaBib{}
	if err := xml.Unmarshal(body, bib); err != nil || bib.Record == nil {
		return nil, almaError(r, "402209", "Given bib xml is invalid."), false
	}
	bib.Title = bib.Record.get("245", "a")
	return bib, reply{}, true
}

// ---- Holdings

func (s *Server) almaGetHolding(r *http.Request) reply {
	if h := s.savedHolding(r.PathValue("mms"), r.PathValue("holding")); h != nil {
		return xmlReply(h)
	}
	return s.almaGet(r)
}

func (s *Server) savedHolding(mms, id string) *almaHolding {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if h := s.state.holdings[id]; h != nil && h.mms == mms {
		return h
	}
	return nil
}

func (s *Server) almaCreateHolding(r *http.Request, body []byte) reply {
	h, rep, ok := parseHolding(r, body)
	if !ok {
		return rep
	}
	if rep, ok := s.almaHasBib(r); !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h.ID = s.almaID("22")
	h.created = true
	s.state.holdings[h.ID] = h
	return xmlReply(h)
}

func (s *Server) almaUpdateHolding(r *http.Request, body []byte) reply {
	h, rep, ok := parseHolding(r, body)
	if !ok {
		return rep
	}
	if rep, ok := s.almaHasHolding(r); !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h.ID = r.PathValue("holding")
	if old := s.state.holdings[h.ID]; old != nil {
		h.created = old.created
	}
	s.state.holdings[h.ID] = h
	return xmlReply(h)
}

func parseHolding(r *http.Request, body []byte) (*almaHolding, reply, bool) {
	if isJSON(r) {
		return nil, almaError(r, "60105", "JSON is not supported for this API."), false
	}
	h := &almaHolding{mms: r.PathValue("mms")}
	if err := xml.Unmarshal(body, h); err != nil || h.Record == nil {
		return nil, almaError(r, "402211", "Given holding xml is invalid."), false
	}
	return h, reply{}, true
}

// ---- Items

func (s *Server) almaGetItem(r *http.Request) reply {
	s.mu.RLock()
	item := s.state.items[r.PathValue("pid")]
	s.mu.RUnlock()
	if item != nil && item.mms == r.PathValue("mms") {
		return jsonReply(http.StatusOK, item.doc)
	}
	return s.almaGet(r)
}

// almaFindItem is GET /items?item_barcode=. Alma answers it with a redirect,
// which has already been followed by the time we see the reply.
func (s *Server) almaFindItem(r *http.Request) reply {
	barcode := r.URL.Query().Get("item_barcode")
	s.mu.RLock()
	for _, item := range s.state.items {
		if item.barcode() == barcode {
			defer s.mu.RUnlock()
			return jsonReply(http.StatusOK, item.doc)
		}
	}
	s.mu.RUnlock()

	rep := s.almaGet(r)
	if doc, err := parseObject(rep.body); rep.ok() && err == nil {
		pid, _ := object(doc, "item_data")["pid"].(string)
		s.mu.RLock()
		defer s.mu.RUnlock()
		if s.state.items[pid] != nil {
			// We changed this item's barcode, so it isn't there anymore
			return almaError(r, "401689", "No items found for barcode "+barcode+".")
		}
	}
	return rep
}

// almaListItems adds our items to the real list, and swaps in the ones we've
// changed. It follows Alma in only returning ten unless there's a limit.
func (s *Server) almaListItems(r *http.Request) reply {
	mms, holding := r.PathValue("mms"), r.PathValue("holding")
	limit := queryInt(r, "limit", 10)

	s.mu.RLock()
	bib, h := s.state.bibs[mms], s.state.holdings[holding]
	var ours []*almaItem
	for _, item := range s.state.items {
		if item.mms == mms && (holding == "ALL" || item.holding == holding) {
			ours = append(ours, item)
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(ours, func(a, b *almaItem) int { return strings.Compare(a.pid, b.pid) })

	if (bib != nil && bib.created) || (h != nil && h.created) {
		// Alma has never heard of this one, so ours are all there are
		page := ours[min(queryInt(r, "offset", 0), len(ours)):]
		docs := []any{}
		for _, item := range page[:min(limit, len(page))] {
			docs = append(docs, item.doc)
		}
		return jsonReply(http.StatusOK, map[string]any{"item": docs, "total_record_count": len(ours)})
	}

	rep := s.almaGet(r)
	if len(ours) == 0 || !rep.ok() {
		return rep
	}
	list, err := parseObject(rep.body)
	if err != nil {
		return unreachable(fmt.Errorf("the item list isn't JSON: %w", err))
	}
	docs, _ := list["item"].([]any)
	added := 0
	for _, item := range ours {
		if item.created {
			added++
			if len(docs) < limit {
				docs = append(docs, item.doc)
			}
			continue
		}
		for i, d := range docs {
			if d, ok := d.(map[string]any); ok && object(d, "item_data")["pid"] == item.pid {
				docs[i] = item.doc
			}
		}
	}
	total, _ := strconv.Atoi(fmt.Sprint(list["total_record_count"]))
	list["item"] = docs
	list["total_record_count"] = total + added
	return jsonReply(http.StatusOK, list)
}

func (s *Server) almaCreateItem(r *http.Request, body []byte) reply {
	item, rep, ok := parseItem(r, body)
	if !ok {
		return rep
	}
	if rep, ok := s.almaHasHolding(r); !ok {
		return rep
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item.pid = s.almaID("23")
	item.created = true
	object(item.doc, "item_data")["creation_date"] = almaToday()
	return s.saveItem(r, item)
}

func (s *Server) almaUpdateItem(r *http.Request, body []byte) reply {
	item, rep, ok := parseItem(r, body)
	if !ok {
		return rep
	}
	rep = s.almaGetItem(r)
	if !rep.ok() {
		return rep
	}
	current, err := parseObject(rep.body)
	if err != nil {
		return unreachable(fmt.Errorf("the current item isn't JSON: %w", err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item.pid = r.PathValue("pid")
	if old := s.state.items[item.pid]; old != nil {
		item.created = old.created
	}
	object(item.doc, "item_data")["creation_date"] = object(current, "item_data")["creation_date"]
	return s.saveItem(r, item)
}

// saveItem fills in the parts of an item that Alma controls, and stores it. The
// caller must hold mu.
func (s *Server) saveItem(r *http.Request, item *almaItem) reply {
	data := object(item.doc, "item_data")
	data["pid"] = item.pid
	data["modification_date"] = almaToday()

	bib := object(item.doc, "bib_data")
	bib["mms_id"] = item.mms
	if b := s.state.bibs[item.mms]; b != nil {
		bib["title"] = b.Title
	}
	holding := object(item.doc, "holding_data")
	holding["holding_id"] = item.holding
	if h := s.state.holdings[item.holding]; h != nil {
		holding["call_number"] = h.Record.get("852", "h")
	}
	item.doc["link"] = fmt.Sprintf("http://%s%sbibs/%s/holdings/%s/items/%s", r.Host, almaPrefix, item.mms, item.holding, item.pid)
	s.state.items[item.pid] = item
	return jsonReply(http.StatusOK, item.doc)
}

func parseItem(r *http.Request, body []byte) (*almaItem, reply, bool) {
	doc, err := parseObject(body)
	if err == nil {
		if _, ok := doc["item_data"].(map[string]any); !ok {
			err = fmt.Errorf("no item_data")
		}
	}
	if err != nil {
		return nil, almaError(r, "40166404", "An invalid field has been entered in the item object."), false
	}
	return &almaItem{mms: r.PathValue("mms"), holding: r.PathValue("holding"), doc: doc}, reply{}, true
}

// ---- Sets and jobs

func (s *Server) almaUpdateSet(r *http.Request, body []byte) reply {
	if op := r.URL.Query().Get("op"); op != "replace_members" {
		return almaError(r, "60111", "Invalid operation.")
	}
	set, err := parseObject(body)
	if err != nil {
		return almaError(r, "60113", "Input set with no members.")
	}
	members, _ := object(set, "members")["member"].([]any)
	if len(members) == 0 {
		return almaError(r, "60113", "Input set with no members.")
	}
	for _, m := range members {
		if m, ok := m.(map[string]any); !ok || m["id"] == nil || m["id"] == "" {
			return almaError(r, "60114", "Input set with no member ID.")
		}
	}
	set["id"] = r.PathValue("set")
	set["number_of_members"] = map[string]any{"value": len(members)}
	return jsonReply(http.StatusOK, set)
}

func (s *Server) almaRunJob(r *http.Request, body []byte) reply {
	if op := r.URL.Query().Get("op"); op != "run" {
		return almaError(r, "402221", "Operation is not supported.")
	}
	job, err := parseObject(body)
	if err != nil {
		return almaError(r, "402228", "Mandatory parameter is missing from input.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	j := &almaJob{id: r.PathValue("job"), instance: s.almaID("99"), at: time.Now()}
	s.state.jobs[j.instance] = j
	job["id"] = j.id
	job["additional_info"] = map[string]any{
		"value": "[mock] Job " + j.id + " triggered",
		"link":  fmt.Sprintf("http://%s%sconf/jobs/%s/instances/%s", r.Host, almaPrefix, url.PathEscape(j.id), j.instance),
	}
	return jsonReply(http.StatusOK, job)
}

// almaGetJob always says the job is done. The app doesn't look until after its
// first JOB_WAIT_TIME.
func (s *Server) almaGetJob(r *http.Request) reply {
	s.mu.RLock()
	job := s.state.jobs[r.PathValue("instance")]
	s.mu.RUnlock()
	if job == nil || job.id != r.PathValue("job") {
		return s.almaGet(r)
	}
	at := job.at.UTC().Format(time.RFC3339)
	return jsonReply(http.StatusOK, map[string]any{
		"id":           job.instance,
		"name":         "[mock] Job " + job.id,
		"submitted_by": map[string]any{"value": "API"},
		"submit_time":  at,
		"start_time":   at,
		"end_time":     at,
		"progress":     100,
		"status":       map[string]any{"value": "COMPLETED_SUCCESS", "desc": "Completed Successfully"},
		"alert":        []any{},
		"counter":      []any{},
		"job_info":     map[string]any{"id": job.id, "name": "[mock] Job " + job.id},
	})
}

// ---- Helpers

func almaToday() string { return time.Now().UTC().Format("2006-01-02") + "Z" }

func isJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Content-Type"), "json")
}

func queryInt(r *http.Request, name string, fallback int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func xmlReply(v any) reply {
	data, err := xml.Marshal(v)
	if err != nil {
		// Everything we encode was just decoded from XML
		panic(err)
	}
	return reply{status: http.StatusOK, ctype: "application/xml;charset=UTF-8", body: append([]byte(xml.Header), data...)}
}

func almaError(r *http.Request, code, message string) reply {
	if strings.Contains(r.Header.Get("Accept"), "json") {
		return jsonReply(http.StatusBadRequest, map[string]any{
			"errorsExist": true,
			"errorList": map[string]any{"error": []any{
				map[string]string{"errorCode": code, "errorMessage": message, "trackingId": "mock"},
			}},
			"result": nil,
		})
	}
	type xmlError struct {
		Code     string `xml:"errorCode"`
		Message  string `xml:"errorMessage"`
		Tracking string `xml:"trackingId"`
	}
	rep := xmlReply(struct {
		XMLName xml.Name `xml:"http://com/exlibris/urm/general/xmlbeans web_service_result"`
		Exist   bool     `xml:"errorsExist"`
		Error   xmlError `xml:"errorList>error"`
	}{Exist: true, Error: xmlError{code, message, "mock"}})
	rep.status = http.StatusBadRequest
	return rep
}

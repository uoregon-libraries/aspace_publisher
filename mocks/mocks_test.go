package main

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// realServices stands in for all of the outside services. It keeps a list of
// what it was asked to do, because the most important thing to test is what
// never gets there.
type realServices struct {
	*httptest.Server
	mu   sync.Mutex
	seen []string
}

const (
	realResource = `{"lock_version":63,"title":"Kurt Werth papers","uri":"/repositories/2/resources/2023","created_by":"amunsell","user_defined":{"string_1":"18421997"}}`
	realItem     = `{"bib_data":{"mms_id":"991852"},"holding_data":{"holding_id":"221852"},"item_data":{"pid":"231852","barcode":"350","creation_date":"2018-03-07Z"}}`
	realHolding  = `<holding><holding_id>221852</holding_id><record><leader>nx</leader><datafield tag="852" ind1="8" ind2=" "><subfield code="h">Coll 1</subfield></datafield></record></holding>`
	realBib      = `<bib><mms_id>991852</mms_id><record><leader>x</leader></record></bib>`
	marcXML      = `<record><leader>00000npcaa2200000 i 4500</leader><controlfield tag="008">240910i</controlfield><datafield ind1="1" ind2="0" tag="245"><subfield code="a">Friends &amp; records</subfield></datafield></record>`
)

func newRealServices(t *testing.T) *realServices {
	real := &realServices{}
	mux := http.NewServeMux()
	answer := func(pattern, ctype, body string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ctype)
			io.WriteString(w, body)
		})
	}
	answer("POST /staff/api/users/{user}/login", "application/json", `{"session":"abc"}`)
	answer("GET /staff/api/repositories/2/resources/2023", "application/json", realResource)
	answer("GET /almaws/v1/bibs/991852", "application/xml", realBib)
	answer("GET /almaws/v1/bibs", "application/xml", realBib)
	answer("GET /almaws/v1/bibs/991852/holdings/221852", "application/xml", realHolding)
	answer("GET /almaws/v1/bibs/991852/holdings/221852/items/231852", "application/json", realItem)
	answer("GET /almaws/v1/bibs/991852/holdings/ALL/items", "application/json", `{"item":[`+realItem+`],"total_record_count":1}`)
	answer("POST /worldcat/manage/bibs/validate/validateFull", "application/json", `{"status":{"summary":"VALID"}}`)
	answer("GET /worldcat/manage/bibs/18421997", "application/marcxml+xml", marcXML)
	answer("POST /tools/validation-process.php", "text/html", `<p class="success">valid!</p>`)
	mux.HandleFunc("GET /almaws/v1/items", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/almaws/v1/bibs/991852/holdings/221852/items/231852?"+r.URL.RawQuery, http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if name, pass, _ := r.BasicAuth(); name != "real-wskey" || pass != "real-secret" {
			t.Errorf("OCLC got credentials %q and %q", name, pass)
		}
		io.WriteString(w, `{"access_token":"tk_1"}`)
	})
	mux.HandleFunc("POST /tools/login.php", func(w http.ResponseWriter, r *http.Request) {
		if name, pass := r.FormValue("username"), r.FormValue("password"); name != "real-user" || pass != "real-pass" {
			t.Errorf("Archives West got credentials %q and %q", name, pass)
		}
		http.SetCookie(w, &http.Cookie{Name: "PHPSESSID", Value: "sess1", Path: "/", HttpOnly: true})
		http.Redirect(w, r, "/tools/index.php", http.StatusFound)
	})
	answer("GET /tools/index.php", "text/html", "hi")

	real.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		real.mu.Lock()
		real.seen = append(real.seen, r.Method+" "+r.URL.Path)
		real.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/almaws/") && r.URL.Query().Get("apikey") != "real-key" {
			t.Errorf("Alma got API key %q", r.URL.Query().Get("apikey"))
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(real.Close)
	return real
}

func (real *realServices) requests() []string {
	real.mu.Lock()
	defer real.mu.Unlock()
	return slices.Clone(real.seen)
}

type harness struct {
	t    *testing.T
	real *realServices
	s    *Server
	url  string
}

func setup(t *testing.T) *harness {
	real := newRealServices(t)
	s := NewServer(Config{
		AspaceURL: real.URL + "/staff/api/", AlmaURL: real.URL + "/almaws/v1/", AlmaKey: "real-key",
		OclcURL: real.URL + "/worldcat", OclcAuthURL: real.URL + "/token?scope=x", OclcName: "real-wskey", OclcPass: "real-secret",
		AwestURL: real.URL + "/tools/", AwestName: "real-user", AwestPass: "real-pass", ArkURLBase: real.URL + "/ark:",
	})
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &harness{t, real, s, srv.URL}
}

// do sends a request, checks the status, and returns the body
func (h *harness) do(want int, method, path, body string, headers ...string) string {
	h.t.Helper()
	target := path
	if !strings.HasPrefix(path, "http") {
		target = h.url + path
	}
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		h.t.Fatalf("%s %s: got %d, want %d: %s", method, path, resp.StatusCode, want, data)
	}
	return string(data)
}

func (h *harness) contains(got string, wants ...string) {
	h.t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			h.t.Errorf("missing %q in: %s", want, got)
		}
	}
}

// field digs a value out of a JSON object, e.g. "item_data.pid"
func (h *harness) field(body, path string) string {
	h.t.Helper()
	m, err := parseObject([]byte(body))
	if err != nil {
		h.t.Fatalf("%v: %s", err, body)
	}
	keys := strings.Split(path, ".")
	for _, k := range keys[:len(keys)-1] {
		m = object(m, k)
	}
	return fmt.Sprint(m[keys[len(keys)-1]])
}

func between(s, start, end string) string {
	_, s, _ = strings.Cut(s, start)
	s, _, _ = strings.Cut(s, end)
	return s
}

// TestNoWritesGetOut tries every method on everything we can think of, and
// checks that the only things to come out the other side are GETs and the POSTs
// that are meant to
func TestNoWritesGetOut(t *testing.T) {
	h := setup(t)
	paths := []string{
		"/", "/nope", "/aspace/", "/aspace/repositories/2/resources", "/aspace/repositories/2/resources/2023",
		"/aspace/repositories/2/digital_objects", "/aspace/repositories/2/events", "/aspace/repositories/2/events/1",
		"/aspace/repositories/2/resources/2023/publish", "/aspace/repositories/2/top_containers/bulk/barcodes",
		"/aspace/repositories/2/top_containers/batch", "/aspace/repositories/2/agents/1", "/aspace/users/me/login",
		"/aspace/users/me", "/aspace/logout", "/aspace/users/%2e%2e%2f%2e%2e%2frepositories%2f2/login",
		"/almaws/v1/bibs", "/almaws/v1/bibs/991852", "/almaws/v1/bibs/1", "/almaws/v1/bibs/991852/holdings",
		"/almaws/v1/bibs/991852/holdings/221852", "/almaws/v1/bibs/991852/holdings/221852/items",
		"/almaws/v1/bibs/991852/holdings/221852/items/231852", "/almaws/v1/bibs/991852/requests", "/almaws/v1/items",
		"/almaws/v1/conf/sets", "/almaws/v1/conf/sets/1?op=replace_members", "/almaws/v1/conf/sets/1?op=delete_members",
		"/almaws/v1/conf/jobs/1?op=run", "/almaws/v1/conf/jobs/1/instances/1", "/almaws/v1/users/me",
		"/worldcat/manage/bibs", "/worldcat/manage/bibs/18421997", "/worldcat/manage/bibs/validate/validateFull",
		"/worldcat/manage/bibs/validate/other", "/worldcat/manage/institution/holdings/1/set",
		"/worldcat/manage/institution/holdings/1/unset", "/worldcat/manage/lbds", "/oclc-token",
		"/tools/login.php", "/tools/validation-process.php", "/tools/upload-process.php", "/tools/delete.php",
		"/ark:80444/xv1", "/ark:/80444/xv1",
	}
	bodies := []string{"", "{}", realResource, realItem, realBib, realHolding, marcXML,
		`{"members":{"member":[{"id":"1"}]}}`}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		for _, path := range paths {
			for _, body := range bodies {
				req, _ := http.NewRequest(method, h.url+path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer x")
				// Not the default client, which would follow redirects for us
				resp, err := http.DefaultTransport.RoundTrip(req)
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}
	}

	safe := []string{"POST /token", "POST /tools/login.php", "POST /tools/validation-process.php", "POST /worldcat/manage/bibs/validate/validateFull"}
	count := map[string]int{}
	for _, got := range h.real.requests() {
		login := strings.HasPrefix(got, "POST /staff/api/users/") && strings.HasSuffix(got, "/login")
		if !strings.HasPrefix(got, "GET ") && !login && !slices.Contains(safe, got) {
			t.Errorf("reached a real service: %s", got)
		}
		if strings.HasPrefix(got, "GET /tools/") && got != "GET /tools/index.php" {
			t.Errorf("reached a PHP page: %s", got)
		}
		count[got]++
	}
	for _, want := range safe {
		if count[want] == 0 {
			t.Errorf("%s should have been passed along", want)
		}
	}
}

func TestAspace(t *testing.T) {
	h := setup(t)
	const path = "/aspace/repositories/2/resources/2023"
	h.contains(h.do(200, "POST", "/aspace/users/me/login", "password=x"), `"session":"abc"`)

	// An update replaces the record, and later reads see it
	changed := strings.Replace(realResource, "18421997", "999", 1)
	got := h.do(200, "POST", path, changed)
	h.contains(got, `"status":"Updated"`, `"id":2023`, `"lock_version":64`, `"uri":"/repositories/2/resources/2023"`)
	got = h.do(200, "GET", path, "")
	h.contains(got, `"string_1":"999"`, `"lock_version":64`, `"created_by":"amunsell"`)

	// The same update again is out of date
	h.contains(h.do(409, "POST", path, changed), "has been modified since you fetched it")
	h.do(200, "POST", path, got)
	h.contains(h.do(409, "POST", path, `{}`), "must provide a lock_version")
	h.do(400, "POST", path, `[`)
	h.do(404, "POST", "/aspace/repositories/2/resources/5", realResource)

	// Created records can be read back
	got = h.do(200, "POST", "/aspace/repositories/2/digital_objects", `{"title":"A <b> & c"}`)
	h.contains(got, `"status":"Created"`, `"lock_version":0`, `"warnings":[]`)
	h.contains(h.do(200, "GET", "/aspace"+h.field(got, "uri"), ""), `"title":"A <b> & c"`)
	h.contains(h.do(501, "POST", "/aspace/repositories/2/resources", `{}`), "blocked")
}

func TestAlmaCreate(t *testing.T) {
	h := setup(t)
	xmlType := []string{"Content-Type", "application/xml", "Accept", "application/xml"}
	jsonType := []string{"Content-Type", "application/json", "Accept", "application/json"}

	got := h.do(200, "POST", "/almaws/v1/bibs?apikey=mocked", `<bib><suppress_from_publishing>false</suppress_from_publishing>`+marcXML+`</bib>`, xmlType...)
	mms := between(got, "<mms_id>", "</mms_id>")
	if !number.MatchString(mms) || !strings.HasPrefix(mms, "99") {
		t.Fatalf("bad MMS ID %q in %s", mms, got)
	}
	bibPath := "/almaws/v1/bibs/" + mms
	h.contains(h.do(200, "GET", bibPath, ""), mms, "<title>Friends &amp; records</title>", `<subfield code="a">Friends &amp; records</subfield>`)

	got = h.do(200, "POST", bibPath+"/holdings", realHolding, xmlType...)
	holding := between(got, "<holding_id>", "</holding_id>")
	if holding == "221852" || !number.MatchString(holding) {
		t.Fatalf("bad holding ID %q in %s", holding, got)
	}
	h.contains(h.do(200, "GET", bibPath+"/holdings/"+holding, ""), holding, "Coll 1")
	h.contains(h.do(200, "GET", "/almaws/v1/bibs?holdings_id="+holding, ""), "<bib><mms_id>"+mms)

	for i := range 12 {
		got = h.do(200, "POST", bibPath+"/holdings/"+holding+"/items", fmt.Sprintf(`{"holding_data":{},"item_data":{"barcode":"b%d"}}`, i), jsonType...)
	}
	pid := h.field(got, "item_data.pid")
	itemPath := bibPath + "/holdings/" + holding + "/items/" + pid
	h.contains(h.do(200, "GET", itemPath, ""), `"call_number":"Coll 1"`, `"title":"Friends & records"`)
	h.contains(h.do(200, "GET", "/almaws/v1/items?item_barcode=b11", ""), pid)

	list := h.do(200, "GET", bibPath+"/holdings/ALL/items?view=brief", "")
	if n := strings.Count(list, `"pid"`); n != 10 || h.field(list, "total_record_count") != "12" {
		t.Errorf("got %d items, want Alma's default of 10 out of 12", n)
	}
	list = h.do(200, "GET", bibPath+"/holdings/ALL/items?limit=100&offset=5", "")
	if n := strings.Count(list, `"pid"`); n != 7 {
		t.Errorf("got %d items, want the last 7", n)
	}

	// Nothing about any of this needed to ask Alma
	if seen := h.real.requests(); len(seen) != 0 {
		t.Errorf("asked Alma about made-up records: %v", seen)
	}
}

func TestAlmaUpdate(t *testing.T) {
	h := setup(t)
	const bib, holding, item = "/almaws/v1/bibs/991852", "/almaws/v1/bibs/991852/holdings/221852", "/almaws/v1/bibs/991852/holdings/221852/items/231852"

	// Real records are readable, and barcode lookups follow Alma's redirect
	h.contains(h.do(200, "GET", bib+"?apikey=mocked", ""), "991852")
	h.contains(h.do(200, "GET", "/almaws/v1/items?item_barcode=350", ""), "231852")

	h.contains(h.do(200, "PUT", bib, `<bib>`+marcXML+`</bib>`), "<mms_id>991852</mms_id>", "Friends")
	h.contains(h.do(200, "GET", bib, ""), "Friends")
	h.contains(h.do(200, "GET", "/almaws/v1/bibs?holdings_id=221852", ""), "Friends")
	h.contains(h.do(200, "PUT", holding, strings.Replace(realHolding, "Coll 1", "Coll 2", 1)), "<holding_id>221852</holding_id>")
	h.contains(h.do(200, "GET", holding, ""), "Coll 2")

	// The PID doesn't have to be in the body
	got := h.do(200, "PUT", item, `{"item_data":{"barcode":"351"}}`, "Content-Type", "application/json")
	h.contains(got, `"pid":"231852"`, `"creation_date":"2018-03-07Z"`)
	h.contains(h.do(200, "GET", "/almaws/v1/items?item_barcode=351", ""), "231852")
	h.contains(h.do(400, "GET", "/almaws/v1/items?item_barcode=350", "", "Accept", "application/json"), "No items found for barcode 350.")

	// The item list has the changed one, and a new one
	h.do(200, "POST", holding+"/items", `{"item_data":{"barcode":"352"}}`)
	list := h.do(200, "GET", bib+"/holdings/ALL/items", "")
	h.contains(list, `"351"`, `"352"`, `"total_record_count":2`)
	if strings.Contains(list, `"350"`) {
		t.Errorf("the list has the old barcode: %s", list)
	}

	// Mistakes fail like they would for real
	h.do(404, "PUT", "/almaws/v1/bibs/5", `<bib>`+marcXML+`</bib>`)
	h.do(404, "POST", "/almaws/v1/bibs/5/holdings", realHolding)
	h.contains(h.do(400, "POST", "/almaws/v1/bibs", `<bib>`), "<errorCode>402209</errorCode>")
	h.contains(h.do(400, "POST", "/almaws/v1/bibs", `{}`, "Content-Type", "application/json"), "60105")
	h.contains(h.do(400, "POST", holding+"/items", `{}`, "Accept", "application/json"), `"errorCode":"40166404"`)
}

func TestAlmaJob(t *testing.T) {
	h := setup(t)
	h.contains(h.do(200, "POST", "/almaws/v1/conf/sets/123?op=replace_members", `{"members":{"member":[{"id":"99"}]}}`), `"id":"123"`)
	h.contains(h.do(400, "POST", "/almaws/v1/conf/sets/123?op=replace_members", `{"members":{"member":[]}}`), "60113")
	got := h.do(200, "POST", "/almaws/v1/conf/jobs/M1?op=run&apikey=mocked", `{"parameter":[]}`)
	link := h.field(got, "additional_info.link")
	if !strings.HasPrefix(link, h.url) {
		t.Fatalf("the job link %q goes somewhere else", link)
	}
	if status := h.field(h.do(200, "GET", link, ""), "status.value"); status != "COMPLETED_SUCCESS" {
		t.Errorf("got job status %q", status)
	}
}

func TestOclc(t *testing.T) {
	h := setup(t)
	auth := []string{"Authorization", "Bearer tk_1"}
	h.contains(h.do(200, "POST", "/oclc-token", ""), "tk_1")
	h.contains(h.do(200, "POST", "/worldcat/manage/bibs/validate/validateFull", marcXML, auth...), "VALID")
	h.do(401, "POST", "/worldcat/manage/bibs", marcXML, "Authorization", "Bearer ")
	h.contains(h.do(400, "POST", "/worldcat/manage/bibs", "<oops", auth...), "parsing errors")

	got := h.do(200, "POST", "/worldcat/manage/bibs", marcXML, auth...)
	num := between(got, `<controlfield tag="001">on`, "<")
	if !number.MatchString(num) {
		t.Fatalf("bad OCLC number %q in %s", num, got)
	}
	h.contains(got, "(OCoLC)"+num, "Friends &amp; records", "00000npcaa2200000 i 4500")
	if again := h.do(200, "GET", "/worldcat/manage/bibs/"+num, "", auth...); again != got {
		t.Errorf("read back something different: %s", again)
	}

	// Replacing keeps the number, and doesn't pile up 035s
	h.do(200, "PUT", "/worldcat/manage/bibs/18421997", marcXML, auth...)
	got = h.do(200, "GET", "/worldcat/manage/bibs/18421997", "", auth...)
	got = h.do(200, "PUT", "/worldcat/manage/bibs/18421997", got, auth...)
	h.contains(got, `<controlfield tag="001">ocm18421997</controlfield>`)
	if n := strings.Count(got, "(OCoLC)"); n != 1 {
		t.Errorf("got %d OCLC numbers in 035: %s", n, got)
	}

	set := "/worldcat/manage/institution/holdings/" + num + "/set"
	h.contains(h.do(200, "POST", set, "", auth...), `"success":true`)
	h.contains(h.do(200, "POST", set, "", auth...), `"success":false`, "already set")
}

func TestArchivesWest(t *testing.T) {
	h := setup(t)
	resp, err := http.PostForm(h.url+"/tools/login.php", url.Values{"username": {"mocked"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if c := resp.Header.Get("Set-Cookie"); c != "PHPSESSID=sess1; Path=/" {
		t.Errorf("got cookie %q", c)
	}

	upload := func(vals map[string]string) string {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		file, _ := form.CreateFormFile("ead", "ORU_Coll100.xml")
		io.WriteString(file, "<ead/>")
		for k, v := range vals {
			form.WriteField(k, v)
		}
		form.Close()
		return h.do(200, "POST", "/tools/upload-process.php", body.String(), "Content-Type", form.FormDataContentType())
	}
	h.do(404, "GET", "/ark:80444/xv1", "")
	h.contains(upload(nil), `class="errors"`, "no ARK")
	h.contains(upload(map[string]string{"ark": "80444/xv1"}), `class="success"`, "ORU_Coll100.xml", "80444/xv1")
	h.contains(h.do(200, "GET", "/ark:80444/xv1", ""), `id="toc"`)
	h.contains(h.do(200, "GET", "/ark:/80444/xv1", ""), `id="toc"`)
	h.contains(upload(map[string]string{"ark": "80444/xv1"}), `class="errors"`)
	h.contains(upload(map[string]string{"ark": "80444/xv1", "replace": "1"}), `class="success"`)
}

func TestJournal(t *testing.T) {
	h := setup(t)
	journal := httptest.NewServer(h.s.journal)
	defer journal.Close()
	h.contains(h.do(200, "GET", journal.URL, ""), "Nothing yet")

	h.do(200, "POST", "/aspace/users/me/login", "password=hunter2", "Content-Type", "application/x-www-form-urlencoded")
	h.do(200, "POST", "/almaws/v1/bibs?apikey=sekrit", `<bib>`+marcXML+`</bib>`)
	h.do(501, "DELETE", "/almaws/v1/bibs/991852?apikey=sekrit", "")

	list := h.do(200, "GET", journal.URL, "")
	h.contains(list, "POST /almaws/v1/bibs?apikey=REDACTED", "BLOCKED", `href="/2"`)
	detail := h.do(200, "GET", journal.URL+"/1", "")
	h.contains(detail, "&lt;bib&gt;", "Friends")
	for _, secret := range []string{"hunter2", "sekrit"} {
		if strings.Contains(list+detail, secret) {
			t.Errorf("the journal has %q in it", secret)
		}
	}
	h.do(404, "GET", journal.URL+"/3", "")
}

func TestUnreachableHidesKey(t *testing.T) {
	h := setup(t)
	h.real.Close()
	got := h.do(502, "GET", "/almaws/v1/bibs/1", "")
	if strings.Contains(got, "real-key") {
		t.Errorf("leaked the API key: %s", got)
	}
}

func TestConcurrentWrites(t *testing.T) {
	h := setup(t)
	var wg sync.WaitGroup
	ids := make([]string, 50)
	for i := range ids {
		wg.Go(func() {
			ids[i] = h.field(h.do(200, "POST", "/aspace/repositories/2/events", `{}`), "id")
			h.do(200, "GET", "/aspace/repositories/2/events/"+ids[i], "")
		})
	}
	wg.Wait()
	slices.Sort(ids)
	if n := len(slices.Compact(ids)); n != 50 {
		t.Errorf("got %d different IDs, want 50", n)
	}
}

package main

import (
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Journal lists every write that was mocked or blocked, so you can see what
// would have been sent. It's also a tiny website for reading them.
type Journal struct {
	mu      sync.RWMutex
	entries []entry
}

type entry struct {
	N        int
	Time     time.Time
	Service  string
	Method   string
	URL      string
	Type     string
	Request  string
	Status   int
	Response string
}

func (j *Journal) add(service string, r *http.Request, body []byte, rep reply) {
	j.mu.Lock()
	defer j.mu.Unlock()
	// No headers, other than the type: they have session IDs and tokens in them
	j.entries = append(j.entries, entry{
		N:        len(j.entries) + 1,
		Time:     time.Now(),
		Service:  service,
		Method:   r.Method,
		URL:      redactURL(r.URL),
		Type:     r.Header.Get("Content-Type"),
		Request:  string(body),
		Status:   rep.status,
		Response: string(rep.body),
	})
}

// redactURL hides the API key
func redactURL(u *url.URL) string {
	q := u.Query()
	if !q.Has("apikey") {
		return u.RequestURI()
	}
	q.Set("apikey", "REDACTED")
	c := *u
	c.RawQuery = q.Encode()
	return c.RequestURI()
}

func (j *Journal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	j.mu.RLock()
	entries := j.entries
	j.mu.RUnlock()

	if r.URL.Path == "/" {
		render(w, "list", entries)
		return
	}
	n, err := strconv.Atoi(r.URL.Path[1:])
	if err != nil || n < 1 || n > len(entries) {
		http.NotFound(w, r)
		return
	}
	render(w, "entry", entries[n-1])
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("could not render %s: %v", name, err)
	}
}

var pages = template.Must(template.New("").Parse(`
{{define "top"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body { font-family: sans-serif; margin: 2rem; }
table { border-collapse: collapse; }
th, td { border: 1px solid #767676; padding: .4rem .6rem; text-align: left; }
pre { border: 1px solid #767676; padding: 1rem; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
{{end}}

{{define "list"}}{{template "top"}}
<title>Mocked writes</title>
</head>
<body>
<h1>Mocked writes</h1>
<p>None of these reached a real service. Restarting the mocks clears the list,
and undoes the changes.</p>
{{if .}}<table>
<thead><tr>
<th scope="col">Write</th><th scope="col">Time</th><th scope="col">Service</th><th scope="col">Request</th><th scope="col">Status</th>
</tr></thead>
<tbody>
{{range .}}<tr>
<th scope="row"><a href="/{{.N}}">Write {{.N}}</a></th><td>{{.Time.Format "15:04:05"}}</td><td>{{.Service}}</td><td>{{.Method}} {{.URL}}</td><td>{{.Status}}</td>
</tr>
{{end}}</tbody>
</table>{{else}}<p>Nothing yet.</p>{{end}}
</body>
</html>
{{end}}

{{define "entry"}}{{template "top"}}
<title>Write {{.N}} - Mocked writes</title>
</head>
<body>
<p><a href="/">All mocked writes</a></p>
<h1>Write {{.N}}: {{.Service}}</h1>
<p>{{.Method}} {{.URL}}</p>
<h2>What the app sent</h2>
{{if .Type}}<p>{{.Type}}</p>{{end}}
<pre>{{.Request}}</pre>
<h2>What the mocks answered: {{.Status}}</h2>
<pre>{{.Response}}</pre>
</body>
</html>
{{end}}
`))

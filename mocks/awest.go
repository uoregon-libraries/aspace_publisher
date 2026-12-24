package main

import (
	"bytes"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

// Archives West has no API or public documentation: these are the pages that
// staff use, and we answer with just the parts of them that the app reads. The
// ".success" and ".errors" markup is from the saved pages in fixtures/, but the
// wording after an upload is made up.

func (s *Server) awestRoutes() {
	// There's no general GET route for /tools/. They're PHP pages, so there's no
	// telling what a GET might do, and the app doesn't need any.
	s.mux.HandleFunc("POST /tools/login.php", s.safe(s.awestLogin))
	s.mux.HandleFunc("POST /tools/validation-process.php", s.safe(s.awestValidate))
	s.mux.HandleFunc("POST /tools/upload-process.php", s.write("Archives West", s.awestUpload))
}

// awestLogin logs in with the real credentials, which the app doesn't have
func (s *Server) awestLogin(r *http.Request, _ []byte) reply {
	form := url.Values{"username": {s.cfg.AwestName}, "password": {s.cfg.AwestPass}}
	header := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	rep, session := s.upstream.postForCookie(r.Context(), awestLogin, "PHPSESSID", header, []byte(form.Encode()))
	if session != nil {
		// Start over: the real one can be limited to HTTPS or to another host
		rep.cookie = &http.Cookie{Name: session.Name, Value: session.Value, Path: "/"}
	}
	return rep
}

func (s *Server) awestValidate(r *http.Request, body []byte) reply {
	return s.upstream.post(r.Context(), awestValidate, "", pick(r.Header, "Cookie", "Content-Type"), body)
}

func (s *Server) awestUpload(r *http.Request, body []byte) reply {
	fields, filename, err := parseUpload(r.Header.Get("Content-Type"), body)
	if err != nil {
		return awestErrors("could not read the form: " + err.Error())
	}
	ark := strings.Trim(fields["ark"], "/")
	var errs []string
	if filename == "" || fields["ead"] == "" {
		errs = append(errs, "no EAD file was uploaded")
	}
	if ark == "" {
		errs = append(errs, "no ARK was given")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.state.arks[ark]; exists && fields["replace"] == "" {
		errs = append(errs, fmt.Sprintf("ARK %s already has a finding aid, and \"replace\" was not set", ark))
	}
	if len(errs) > 0 {
		return awestErrors(errs...)
	}
	s.state.arks[ark] = filename
	return htmlReply(fmt.Sprintf(`<p class="success">[mock] %s for ARK %s was uploaded</p>`, html.EscapeString(filename), html.EscapeString(ark)))
}

// ark is the public page for a finding aid. The app looks for "#toc" to decide
// whether one has been published.
func (s *Server) ark(r *http.Request) reply {
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/ark:")
	s.mu.RLock()
	filename, ok := s.state.arks[strings.Trim(path, "/")]
	s.mu.RUnlock()
	if ok {
		return htmlReply(fmt.Sprintf(`<h1>[mock] %s</h1><div id="toc"></div>`, html.EscapeString(filename)))
	}
	// The base ends with "ark:", so there's no slash to add
	return s.upstream.get(r.Context(), s.cfg.ArkURLBase+path, nil)
}

// parseUpload returns the form's fields, with the file's contents under its own
// field name, and the file's name
func parseUpload(ctype string, body []byte) (fields map[string]string, filename string, err error) {
	_, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		return nil, "", err
	}
	fields = map[string]string{}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return fields, filename, nil
		}
		if err != nil {
			return nil, "", err
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return nil, "", err
		}
		fields[part.FormName()] = string(data)
		if part.FileName() != "" {
			filename = part.FileName()
		}
	}
}

func awestErrors(errs ...string) reply {
	var b strings.Builder
	b.WriteString(`<ul class="errors">`)
	for _, e := range errs {
		fmt.Fprintf(&b, "<li>[mock] %s</li>", html.EscapeString(e))
	}
	b.WriteString("</ul>")
	return htmlReply(b.String())
}

func htmlReply(content string) reply {
	return reply{
		status: http.StatusOK,
		ctype:  "text/html; charset=utf-8",
		body:   []byte("<!DOCTYPE html><html><body>" + content + "</body></html>"),
	}
}

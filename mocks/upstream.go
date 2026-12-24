package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// upstream is the only thing here that talks to the real services. It can send
// a GET anywhere, but a POST only to the URLs in safePosts, so a mistake in a
// handler can't turn into a real write.
type upstream struct {
	client    *http.Client
	safePosts map[safePost]string
}

// safePost names a POST that doesn't change any records. Adding one here is
// what lets it out, so be sure!
type safePost int

const (
	// aspaceLogin and awestLogin start a session. Reads don't work without one.
	aspaceLogin safePost = iota
	awestLogin
	// oclcToken gets an access token, which reads also need
	oclcToken
	// oclcValidate and awestValidate check a record and report what's wrong
	oclcValidate
	awestValidate
)

func newUpstream(cfg Config) *upstream {
	return &upstream{
		// The app gives up after 90 seconds at the most
		client: &http.Client{Timeout: 95 * time.Second, CheckRedirect: onlyFollowGets},
		// A %s is filled in by the handler
		safePosts: map[safePost]string{
			aspaceLogin:   join(cfg.AspaceURL, "users/%s/login"),
			awestLogin:    join(cfg.AwestURL, "login.php"),
			oclcToken:     cfg.OclcAuthURL,
			oclcValidate:  join(cfg.OclcURL, "manage/bibs/validate/%s"),
			awestValidate: join(cfg.AwestURL, "validation-process.php"),
		},
	}
}

// onlyFollowGets keeps a redirect from sending a POST somewhere unexpected
func onlyFollowGets(req *http.Request, via []*http.Request) error {
	if req.Method != http.MethodGet || len(via) >= 10 {
		return http.ErrUseLastResponse
	}
	return nil
}

func join(base, path string) string {
	// Not url.JoinPath, which would escape the %s in safePosts
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

func (u *upstream) get(ctx context.Context, target string, header http.Header) reply {
	return u.do(ctx, u.client, http.MethodGet, target, header, nil)
}

// post sends one of the safe POSTs. The arg is escaped, and goes in the URL if
// there's a place for it.
func (u *upstream) post(ctx context.Context, which safePost, arg string, header http.Header, body []byte) reply {
	return u.do(ctx, u.client, http.MethodPost, u.safeURL(which, arg), header, body)
}

// postForCookie is post, but returns the named cookie as well, even if it was
// set partway through a chain of redirects
func (u *upstream) postForCookie(ctx context.Context, which safePost, name string, header http.Header, body []byte) (reply, *http.Cookie) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return unreachable(err), nil
	}
	client := *u.client
	client.Jar = jar
	target := u.safeURL(which, "")
	rep := u.do(ctx, &client, http.MethodPost, target, header, body)

	parsed, err := url.Parse(target)
	if err != nil {
		return unreachable(err), nil
	}
	for _, c := range jar.Cookies(parsed) {
		if c.Name == name {
			return rep, c
		}
	}
	return rep, nil
}

func (u *upstream) safeURL(which safePost, arg string) string {
	target := u.safePosts[which]
	if strings.Contains(target, "/%s") {
		return strings.Replace(target, "%s", url.PathEscape(arg), 1)
	}
	return target
}

func (u *upstream) do(ctx context.Context, client *http.Client, method, target string, header http.Header, body []byte) reply {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return unreachable(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := client.Do(req)
	if err != nil {
		return unreachable(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return unreachable(err)
	}
	return reply{status: resp.StatusCode, ctype: resp.Header.Get("Content-Type"), body: data}
}

// unreachable reports a failure without the URL, since Alma's has the API key
func unreachable(err error) reply {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return reply{
		status: http.StatusBadGateway,
		ctype:  "text/plain; charset=utf-8",
		body:   fmt.Appendf(nil, "mocks: could not reach the real service: %v\n", err),
	}
}

// pick copies the headers that matter to the real service. Credentials get
// swapped in separately.
func pick(h http.Header, names ...string) http.Header {
	out := http.Header{}
	for _, name := range names {
		if v := h.Get(name); v != "" {
			out.Set(name, v)
		}
	}
	return out
}

// target is the real URL for a request, given the part of its path that belongs
// to the mocks rather than to the service
func target(r *http.Request, base, prefix string) string {
	t := join(base, strings.TrimPrefix(r.URL.EscapedPath(), prefix))
	if r.URL.RawQuery != "" {
		t += "?" + r.URL.RawQuery
	}
	return t
}

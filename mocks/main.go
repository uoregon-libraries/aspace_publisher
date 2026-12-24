// Command mocks stands between aspace_publisher and the outside services it
// talks to. Reads go to the real services. Writes are answered here, using the
// response formats those services document, and never leave.
//
// See docs/mocks.md for how to turn it on, and what it can't tell you.
package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// Config holds the real services' addresses and credentials. The app itself
// gets neither: it's only told how to reach the mocks.
type Config struct {
	AspaceURL string

	AlmaURL string
	AlmaKey string

	OclcURL     string
	OclcAuthURL string
	OclcName    string
	OclcPass    string

	AwestURL   string
	AwestName  string
	AwestPass  string
	ArkURLBase string
}

func configFromEnv() Config {
	var missing []string
	get := func(name string) string {
		v := os.Getenv(name)
		if v == "" {
			missing = append(missing, name)
		}
		return v
	}
	cfg := Config{
		AspaceURL:   get("ASPACE_URL"),
		AlmaURL:     get("ALMA_URL"),
		AlmaKey:     get("ALMA_KEY"),
		OclcURL:     get("OCLC_URL"),
		OclcAuthURL: get("OCLC_AUTH_URL"),
		OclcName:    get("OCLC_NAME"),
		OclcPass:    get("OCLC_PASS"),
		AwestURL:    get("AWEST_URL"),
		AwestName:   get("AWEST_NAME"),
		AwestPass:   get("AWEST_PASS"),
		ArkURLBase:  get("ARK_URL_BASE"),
	}
	if len(missing) > 0 {
		log.Fatalf("not starting: these must be set: %s", strings.Join(missing, ", "))
	}
	return cfg
}

func main() {
	s := NewServer(configFromEnv())

	// The journal gets its own port because it's the only part that's safe to
	// publish. The other one adds real credentials to whatever reads it's sent.
	go func() { log.Fatal(listen(":8080", s.journal)) }()

	log.Print("mocking writes on :80, and listing them on :8080")
	log.Fatal(listen(":80", s))
}

func listen(addr string, h http.Handler) error {
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

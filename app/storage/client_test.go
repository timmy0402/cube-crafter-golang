package storage

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"cubecrafter/app/platform/sigv4"
)

// testConfig is a bucket on S3-compatible storage at endpoint.
func testConfig(endpoint string) Config {
	return Config{
		Region:          "auto",
		Bucket:          "pictures",
		AccessKeyID:     "AKIDEXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
		Endpoint:        endpoint,
	}
}

// testNow is the time every test client signs at.
var testNow = time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)

func newTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	c, err := NewClient(nil, testConfig(endpoint))
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return testNow }
	return c
}

// A GET reaches the object path-style, with the payload hash, the date and an
// Authorization header that signs all three.
func TestGetObject(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Write([]byte("png bytes"))
	}))
	defer srv.Close()

	data, err := newTestClient(t, srv.URL).GetObject(t.Context(), "oll/1.png")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "png bytes" {
		t.Errorf("data = %q", data)
	}
	if got.Method != http.MethodGet || got.URL.EscapedPath() != "/pictures/oll/1.png" {
		t.Errorf("request = %s %s, want GET /pictures/oll/1.png", got.Method, got.URL.EscapedPath())
	}
	if h := got.Header.Get("X-Amz-Content-Sha256"); h != sigv4.EmptyPayloadHash {
		t.Errorf("X-Amz-Content-Sha256 = %q, want the empty payload's hash", h)
	}
	if h := got.Header.Get("X-Amz-Date"); h != "20261218T093000Z" {
		t.Errorf("X-Amz-Date = %q", h)
	}
	auth := regexp.MustCompile(`^AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20261218/auto/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=[0-9a-f]{64}$`)
	if h := got.Header.Get("Authorization"); !auth.MatchString(h) {
		t.Errorf("Authorization = %q, want S3's scope and the three headers signed", h)
	}
}

// The path sent is the path signed, even for characters Go's own escaping
// would leave alone.
func TestGetObjectSendsTheSignedPath(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
	}))
	defer srv.Close()

	if _, err := newTestClient(t, srv.URL).GetObject(t.Context(), "a+b c.png"); err != nil {
		t.Fatal(err)
	}
	if want := "/pictures/a%2Bb%20c.png"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
}

// A refusal is an *Error with the status and S3's code, and never the secret
// or the signature.
func TestGetObjectErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"missing", http.StatusNotFound, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>`, "NoSuchKey"},
		{"refused", http.StatusForbidden, `<Error><Code>AccessDenied</Code></Error>`, "AccessDenied"},
		{"no XML", http.StatusBadGateway, `bad gateway`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sig string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sig = r.Header.Get("Authorization")
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			_, err := newTestClient(t, srv.URL).GetObject(t.Context(), "oll/1.png")
			e, ok := errors.AsType[*Error](err)
			if !ok {
				t.Fatalf("err = %v, want an *Error", err)
			}
			if e.Key != "oll/1.png" || e.Status != tt.status || e.Code != tt.code {
				t.Errorf("error = %+v, want key oll/1.png, status %d, code %q", e, tt.status, tt.code)
			}
			_, signature, _ := strings.Cut(sig, "Signature=")
			if msg := err.Error(); strings.Contains(msg, "wJalrXUtnFEMI") || signature == "" || strings.Contains(msg, signature) {
				t.Errorf("error %q holds the secret or the signature", msg)
			}
		})
	}
}

func TestGetObjectTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, maxObjectSize+1))
	}))
	defer srv.Close()

	_, err := newTestClient(t, srv.URL).GetObject(t.Context(), "big.png")
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

// With no endpoint, an object is addressed on AWS, virtual-hosted.
func TestObjectURLOnAWS(t *testing.T) {
	cfg := testConfig("")
	cfg.Region = "eu-west-2"
	c, err := NewClient(nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := c.objectURL("pll/Aa.png").String(), "https://pictures.s3.eu-west-2.amazonaws.com/pll/Aa.png"; got != want {
		t.Errorf("URL = %s, want %s", got, want)
	}
}

func TestNewClientRefuses(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*Config)
	}{
		{"no region", func(c *Config) { c.Region = "" }},
		{"no bucket", func(c *Config) { c.Bucket = "" }},
		{"no access key", func(c *Config) { c.AccessKeyID = "" }},
		{"no secret", func(c *Config) { c.SecretAccessKey = "" }},
		{"endpoint not a URL", func(c *Config) { c.Endpoint = "storage.example.com" }},
		{"endpoint with a path", func(c *Config) { c.Endpoint = "https://storage.example.com/pictures" }},
		{"endpoint over ftp", func(c *Config) { c.Endpoint = "ftp://storage.example.com" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig("https://storage.example.com")
			tt.modify(&cfg)
			if _, err := NewClient(nil, cfg); err == nil {
				t.Error("NewClient succeeded, want an error")
			}
		})
	}
	// A trailing slash on the endpoint is fine.
	if _, err := NewClient(nil, testConfig("https://storage.example.com/")); err != nil {
		t.Errorf("endpoint with a trailing slash: %v", err)
	}
}

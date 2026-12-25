package secrets

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// testConfig is the key every test client signs with.
var testConfig = Config{
	Region:          "eu-west-2",
	AccessKeyID:     "AKIDEXAMPLE",
	SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
}

// newTestClient returns a client that calls the server at url instead of AWS.
func newTestClient(t *testing.T, url string) *Client {
	t.Helper()
	c, err := NewClient(nil, testConfig)
	if err != nil {
		t.Fatal(err)
	}
	c.url = url + "/"
	c.now = func() time.Time { return time.Date(2026, 12, 24, 9, 30, 0, 0, time.UTC) }
	return c
}

// The request is the one the API reference shows, with the host, the date and
// the operation signed.
func TestGetSecretString(t *testing.T) {
	var got *http.Request
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.Write([]byte(`{"ARN":"arn:aws:secretsmanager:eu-west-2:123456789012:secret:bot-a1b2c3","CreatedDate":1.523477145713E9,"Name":"bot","SecretString":"discord:\n  token: \"abc\"\n","VersionId":"v1","VersionStages":["AWSCURRENT"]}`))
	}))
	defer srv.Close()

	secret, err := newTestClient(t, srv.URL).GetSecretString(t.Context(), "cubecrafter/production")
	if err != nil {
		t.Fatal(err)
	}
	if want := "discord:\n  token: \"abc\"\n"; secret != want {
		t.Errorf("secret = %q, want %q", secret, want)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/" {
		t.Errorf("request = %s %s, want POST /", got.Method, got.URL.Path)
	}
	if want := `{"SecretId":"cubecrafter/production"}`; string(body) != want {
		t.Errorf("body = %s, want %s", body, want)
	}
	if h := got.Header.Get("X-Amz-Target"); h != "secretsmanager.GetSecretValue" {
		t.Errorf("X-Amz-Target = %q", h)
	}
	if h := got.Header.Get("Content-Type"); h != "application/x-amz-json-1.1" {
		t.Errorf("Content-Type = %q", h)
	}
	auth := regexp.MustCompile(`^AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20261224/eu-west-2/secretsmanager/aws4_request, SignedHeaders=host;x-amz-date;x-amz-target, Signature=[0-9a-f]{64}$`)
	if h := got.Header.Get("Authorization"); !auth.MatchString(h) {
		t.Errorf("Authorization = %q, want Secrets Manager's scope and the three headers signed", h)
	}
}

func TestURLIsTheRegions(t *testing.T) {
	c, err := NewClient(nil, testConfig)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://secretsmanager.eu-west-2.amazonaws.com/"; c.url != want {
		t.Errorf("URL = %s, want %s", c.url, want)
	}
}

// A refusal is an *Error with the status and AWS's code, and never the key or
// the signature.
func TestGetSecretStringErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"refused", http.StatusBadRequest, `{"__type":"AccessDeniedException", "message":"User is not authorized"}`, "AccessDeniedException"},
		{"code in a namespace", http.StatusBadRequest, `{"__type":"com.amazonaws.secretsmanager#ResourceNotFoundException"}`, "ResourceNotFoundException"},
		{"no JSON", http.StatusBadGateway, `bad gateway`, ""},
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

			_, err := newTestClient(t, srv.URL).GetSecretString(t.Context(), "bot")
			e, ok := errors.AsType[*Error](err)
			if !ok {
				t.Fatalf("err = %v, want an *Error", err)
			}
			if e.SecretID != "bot" || e.Status != tt.status || e.Code != tt.code {
				t.Errorf("error = %+v, want secret bot, status %d, code %q", e, tt.status, tt.code)
			}
			_, signature, _ := strings.Cut(sig, "Signature=")
			if msg := err.Error(); strings.Contains(msg, "wJalrXUtnFEMI") || signature == "" || strings.Contains(msg, signature) {
				t.Errorf("error %q holds the key or the signature", msg)
			}
		})
	}
}

// A secret stored as binary data, and an answer that breaks off, are refused
// without showing what came.
func TestGetSecretStringRefusesTheAnswer(t *testing.T) {
	tests := []struct{ name, body string }{
		{"binary", `{"Name":"bot","SecretBinary":"c2VjcmV0"}`},
		{"cut short", `{"Name":"bot","SecretString":"c2VjcmV0`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			secret, err := newTestClient(t, srv.URL).GetSecretString(t.Context(), "bot")
			if err == nil || secret != "" {
				t.Fatalf("GetSecretString() = %q, %v; want an error", secret, err)
			}
			if strings.Contains(err.Error(), "c2VjcmV0") {
				t.Errorf("error %q holds the secret", err)
			}
			if isBinary := tt.name == "binary"; errors.Is(err, ErrNoString) != isBinary {
				t.Errorf("err = %v, wraps ErrNoString = %t, want %t", err, !isBinary, isBinary)
			}
		})
	}
}

func TestNewClientRefuses(t *testing.T) {
	tests := []struct {
		name   string
		modify func(*Config)
	}{
		{"no region", func(c *Config) { c.Region = "" }},
		{"no access key", func(c *Config) { c.AccessKeyID = "" }},
		{"no secret", func(c *Config) { c.SecretAccessKey = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig
			tt.modify(&cfg)
			if _, err := NewClient(nil, cfg); err == nil {
				t.Error("NewClient succeeded, want an error")
			}
		})
	}
}

// Package secrets reads secrets from AWS Secrets Manager, with requests signed
// by app/platform/sigv4 rather than through the AWS SDK. In production the bot
// and cmd/migrate use it once, at start, to read their configuration
// (config.Load).
package secrets

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"cubecrafter/app/platform/sigv4"
)

// maxResponseSize is the most GetSecretString reads. A secret is at most 64 KB
// before JSON escapes it.
const maxResponseSize = 1 << 20

// ErrNoString is wrapped by GetSecretString's error for a secret that holds
// binary data instead of text.
var ErrNoString = errors.New("the secret holds no text")

// Config says which region the secrets are in and the key to sign with. The
// key needs secretsmanager:GetSecretValue on each secret it reads.
type Config struct {
	Region          string // such as "eu-west-2"
	AccessKeyID     string
	SecretAccessKey string
}

// Client reads secrets from one region. Create it with NewClient.
type Client struct {
	http   *http.Client
	creds  sigv4.Credentials
	region string
	url    string
	now    func() time.Time
}

// NewClient returns a client for the region in cfg. A nil httpClient uses
// http.DefaultClient. It fails if a field of cfg is empty.
func NewClient(httpClient *http.Client, cfg Config) (*Client, error) {
	required := []struct{ name, value string }{
		{"region", cfg.Region},
		{"access key ID", cfg.AccessKeyID},
		{"secret access key", cfg.SecretAccessKey},
	}
	for _, f := range required {
		if f.value == "" {
			return nil, fmt.Errorf("secrets: no %s", f.name)
		}
	}
	return &Client{
		http:   cmp.Or(httpClient, http.DefaultClient),
		creds:  sigv4.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey},
		region: cfg.Region,
		url:    "https://secretsmanager." + cfg.Region + ".amazonaws.com/",
		now:    time.Now,
	}, nil
}

type getSecretValueRequest struct {
	SecretID string `json:"SecretId"`
}

type getSecretValueResponse struct {
	// SecretString is nil for a secret stored as binary data.
	SecretString *string `json:"SecretString"`
}

// GetSecretString returns the current version of the secret id, its name or
// its ARN. Its errors are an *Error.
func (c *Client) GetSecretString(ctx context.Context, id string) (string, error) {
	body, err := json.Marshal(getSecretValueRequest{SecretID: id})
	if err != nil {
		return "", &Error{SecretID: id, Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return "", &Error{SecretID: id, Err: err}
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "secretsmanager.GetSecretValue")
	sigv4.Sign(req, c.creds, c.region, "secretsmanager", sigv4.PayloadHash(body), c.now())

	resp, err := c.http.Do(req)
	if err != nil {
		return "", &Error{SecretID: id, Err: err}
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, maxResponseSize)
	if resp.StatusCode != http.StatusOK {
		return "", &Error{SecretID: id, Status: resp.StatusCode, Code: errorCode(limited)}
	}
	var secret getSecretValueResponse
	if err := json.UnmarshalRead(limited, &secret); err != nil {
		return "", &Error{SecretID: id, Status: resp.StatusCode, Err: err}
	}
	if secret.SecretString == nil {
		return "", &Error{SecretID: id, Status: resp.StatusCode, Err: ErrNoString}
	}
	return *secret.SecretString, nil
}

// errorCode reads the code from an error body,
// {"__type":"AccessDeniedException","message":"…"}, or returns "" if there is
// none. AWS's protocol allows a namespace before the code ("…#Code").
func errorCode(body io.Reader) string {
	var e struct {
		Type string `json:"__type"`
	}
	if json.UnmarshalRead(body, &e) != nil {
		return ""
	}
	if _, code, found := strings.CutLast(e.Type, "#"); found {
		return code
	}
	return e.Type
}

// Error is a failed GetSecretString. It never holds the key, the signature or
// the secret.
type Error struct {
	SecretID string
	Status   int    // the HTTP status; 0 when no response came
	Code     string // AWS's error code, such as "AccessDeniedException", when it sent one
	Err      error  // what went wrong when there is no code to tell it
}

func (e *Error) Error() string {
	s := "secrets: GetSecretValue " + e.SecretID + ":"
	if e.Status != 0 {
		s += fmt.Sprintf(" %d", e.Status)
	}
	if e.Code != "" {
		s += " " + e.Code
	}
	if e.Err != nil {
		s += " " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

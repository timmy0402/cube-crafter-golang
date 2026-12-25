// Package storage reads objects from S3, or from storage that speaks S3's
// API, with requests signed by app/platform/sigv4 rather than through the AWS
// SDK. The bot uses it once, at startup, to preload the algorithm pictures.
package storage

import (
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"cubecrafter/app/platform/sigv4"
)

// maxObjectSize is the largest object GetObject reads. The pictures are a few
// KB each.
const maxObjectSize = 5 << 20

// ErrTooLarge is wrapped by GetObject's error for an object over 5 MiB.
var ErrTooLarge = errors.New("storage: object over 5 MiB")

// Config says which bucket to read and the key to sign with.
type Config struct {
	Region          string // such as "eu-west-2"; "auto" for some S3-compatible storage
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	// Endpoint is the base URL of S3-compatible storage, such as
	// "https://<account>.r2.cloudflarestorage.com", which is then addressed
	// path-style: {endpoint}/{bucket}/{key}. Empty means AWS S3, addressed
	// as https://{bucket}.s3.{region}.amazonaws.com/{key}.
	Endpoint string
}

// Client reads objects from one bucket. Create it with NewClient.
type Client struct {
	http   *http.Client
	creds  sigv4.Credentials
	region string
	// base is the URL of the bucket, without a trailing slash: an object's
	// URL is base + "/" + key.
	base url.URL
	now  func() time.Time
}

// NewClient returns a client for the bucket in cfg. A nil httpClient uses
// http.DefaultClient. It fails if a field other than Endpoint is empty, or if
// Endpoint isn't an http or https URL with no path.
func NewClient(httpClient *http.Client, cfg Config) (*Client, error) {
	required := []struct{ name, value string }{
		{"region", cfg.Region},
		{"bucket", cfg.Bucket},
		{"access key ID", cfg.AccessKeyID},
		{"secret access key", cfg.SecretAccessKey},
	}
	for _, f := range required {
		if f.value == "" {
			return nil, fmt.Errorf("storage: no %s", f.name)
		}
	}
	var base url.URL
	if cfg.Endpoint == "" {
		base = url.URL{Scheme: "https", Host: cfg.Bucket + ".s3." + cfg.Region + ".amazonaws.com"}
	} else {
		u, err := url.Parse(cfg.Endpoint)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
			strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
			return nil, fmt.Errorf("storage: endpoint %q isn't an http(s) URL with only a host", cfg.Endpoint)
		}
		base = url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/" + cfg.Bucket}
	}
	return &Client{
		http:   cmp.Or(httpClient, http.DefaultClient),
		creds:  sigv4.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey},
		region: cfg.Region,
		base:   base,
		now:    time.Now,
	}, nil
}

// objectURL is the URL of the object key. Its path is sent exactly as it is
// signed (sigv4.EncodePath), where Go's own escaping would leave some
// characters, such as "+", unescaped.
func (c *Client) objectURL(key string) *url.URL {
	u := c.base
	u.Path += "/" + key
	u.RawPath = sigv4.EncodePath(u.Path)
	return &u
}

// GetObject returns the object key, such as "oll/1.png". Its errors are an
// *Error.
func (c *Client) GetObject(ctx context.Context, key string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.objectURL(key).String(), nil)
	if err != nil {
		return nil, &Error{Key: key, Err: err}
	}
	req.Header.Set("X-Amz-Content-Sha256", sigv4.EmptyPayloadHash)
	sigv4.Sign(req, c.creds, c.region, "s3", sigv4.EmptyPayloadHash, c.now())

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &Error{Key: key, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Key: key, Status: resp.StatusCode, Code: errorCode(resp.Body)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxObjectSize+1))
	if err != nil {
		return nil, &Error{Key: key, Status: resp.StatusCode, Err: err}
	}
	if len(data) > maxObjectSize {
		return nil, &Error{Key: key, Status: resp.StatusCode, Err: ErrTooLarge}
	}
	return data, nil
}

// errorCode reads the code from an S3 error body,
// <Error><Code>NoSuchKey</Code>…</Error>, or returns "" if there is none.
func errorCode(body io.Reader) string {
	var e struct {
		Code string `xml:"Code"`
	}
	if xml.NewDecoder(io.LimitReader(body, 4<<10)).Decode(&e) != nil {
		return ""
	}
	return e.Code
}

// Error is a failed GetObject. It never holds the secret or the signature.
type Error struct {
	Key    string
	Status int    // the HTTP status; 0 when no response came
	Code   string // S3's error code, such as "AccessDenied", when it sent one
	Err    error  // what went wrong when there is no status to tell it
}

func (e *Error) Error() string {
	s := "storage: GET " + e.Key + ":"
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

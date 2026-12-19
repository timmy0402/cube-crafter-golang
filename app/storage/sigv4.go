package storage

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

// AWS Signature Version 4, on the standard library: the request is reduced to
// a canonical text, which is hashed into a string to sign, which a key derived
// from the secret signs.

const (
	sigAlgorithm  = "AWS4-HMAC-SHA256"
	amzDateFormat = "20060102T150405Z"
	dayFormat     = "20060102"
	// emptyPayloadHash is the SHA-256 of an empty body, in hex: the payload
	// hash of a GET.
	emptyPayloadHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

// credentials are the access key a request is signed with.
type credentials struct {
	accessKeyID, secretAccessKey string
}

// signature is a request's signature with the texts it was computed from,
// which a test can compare with AWS's own.
type signature struct {
	canonicalRequest string
	stringToSign     string
	signedHeaders    string // the signed header names, ";"-separated
	scope            string // day/region/service/aws4_request
	value            string // the signature, in hex
}

// authorization is the Authorization header that carries s.
func (s signature) authorization(accessKeyID string) string {
	return sigAlgorithm + " Credential=" + accessKeyID + "/" + s.scope +
		", SignedHeaders=" + s.signedHeaders + ", Signature=" + s.value
}

// sign signs req for service in region at now: it sets X-Amz-Date, then
// Authorization. It signs the host and every X-Amz-* header on req, so a
// header to be signed must be set before. payloadHash is the hex SHA-256 of
// the body. req must have no query string: none of this package's requests
// has one, so the canonical query is always empty.
func sign(req *http.Request, c credentials, region, service, payloadHash string, now time.Time) signature {
	now = now.UTC()
	req.Header.Set("X-Amz-Date", now.Format(amzDateFormat))
	s := computeSignature(req, c, region, service, payloadHash, now)
	req.Header.Set("Authorization", s.authorization(c.accessKeyID))
	return s
}

func computeSignature(req *http.Request, c credentials, region, service, payloadHash string, now time.Time) signature {
	headers := map[string]string{"host": cmp.Or(req.Host, req.URL.Host)}
	for name, values := range req.Header {
		lower := strings.ToLower(name)
		if !strings.HasPrefix(lower, "x-amz-") {
			continue
		}
		trimmed := make([]string, len(values))
		for i, v := range values {
			trimmed[i] = strings.Join(strings.Fields(v), " ")
		}
		headers[lower] = strings.Join(trimmed, ",")
	}
	names := slices.Sorted(maps.Keys(headers))
	var canonicalHeaders strings.Builder
	for _, n := range names {
		canonicalHeaders.WriteString(n)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(headers[n])
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(names, ";")

	canonicalRequest := strings.Join([]string{
		req.Method,
		uriEncodePath(req.URL.Path),
		"", // the query
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	day := now.Format(dayFormat)
	scope := day + "/" + region + "/" + service + "/aws4_request"
	sum := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := sigAlgorithm + "\n" + now.Format(amzDateFormat) + "\n" + scope + "\n" + hex.EncodeToString(sum[:])

	key := hmacSHA256([]byte("AWS4"+c.secretAccessKey), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, service)
	key = hmacSHA256(key, "aws4_request")
	return signature{
		canonicalRequest: canonicalRequest,
		stringToSign:     stringToSign,
		signedHeaders:    signedHeaders,
		scope:            scope,
		value:            hex.EncodeToString(hmacSHA256(key, stringToSign)),
	}
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// uriEncodePath encodes a path as SigV4 wants it, which is also how this
// package sends it: every byte but the unreserved characters (A-Z, a-z, 0-9,
// "-", "_", ".", "~") and "/" as %XX with upper-case hex. S3 doesn't
// normalize paths, so the path is encoded once. An empty path is "/".
func uriEncodePath(p string) string {
	if p == "" {
		return "/"
	}
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := range len(p) {
		c := p[i]
		switch {
		case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9',
			c == '-', c == '_', c == '.', c == '~', c == '/':
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
	"time"
)

// TestSignGetVanilla signs the "get-vanilla" case of AWS's signing test suite
// and compares each step with the suite's files:
// https://github.com/awslabs/aws-c-auth/tree/main/tests/aws-signing-test-suite/v4/get-vanilla
// (context.json, header-canonical-request.txt, header-string-to-sign.txt,
// header-signature.txt).
func TestSignGetVanilla(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://example.amazonaws.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := credentials{accessKeyID: "AKIDEXAMPLE", secretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}
	at := time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)

	s := sign(req, c, "us-east-1", "service", emptyPayloadHash, at)

	wantCanonical := "GET\n" +
		"/\n" +
		"\n" +
		"host:example.amazonaws.com\n" +
		"x-amz-date:20150830T123600Z\n" +
		"\n" +
		"host;x-amz-date\n" +
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if s.canonicalRequest != wantCanonical {
		t.Errorf("canonical request =\n%s\nwant\n%s", s.canonicalRequest, wantCanonical)
	}
	wantStringToSign := "AWS4-HMAC-SHA256\n" +
		"20150830T123600Z\n" +
		"20150830/us-east-1/service/aws4_request\n" +
		"bb579772317eb040ac9ed261061d46c1f17a8133879d6129b6e1c25292927e63"
	if s.stringToSign != wantStringToSign {
		t.Errorf("string to sign =\n%s\nwant\n%s", s.stringToSign, wantStringToSign)
	}
	const wantSignature = "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if s.value != wantSignature {
		t.Errorf("signature = %s, want %s", s.value, wantSignature)
	}

	if got := req.Header.Get("X-Amz-Date"); got != "20150830T123600Z" {
		t.Errorf("X-Amz-Date = %q", got)
	}
	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, Signature=" + wantSignature
	if got := req.Header.Get("Authorization"); got != wantAuth {
		t.Errorf("Authorization =\n%s\nwant\n%s", got, wantAuth)
	}
}

// A time in another zone is signed as the same instant in UTC.
func TestSignUsesUTC(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://example.amazonaws.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2015, 8, 30, 7, 36, 0, 0, time.FixedZone("UTC-5", -5*3600))
	s := sign(req, credentials{"AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}, "us-east-1", "service", emptyPayloadHash, at)
	if s.value != "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31" {
		t.Errorf("signature = %s, want get-vanilla's", s.value)
	}
}

func TestEmptyPayloadHash(t *testing.T) {
	sum := sha256.Sum256(nil)
	if got := hex.EncodeToString(sum[:]); got != emptyPayloadHash {
		t.Errorf("SHA-256 of nothing = %s, emptyPayloadHash = %s", got, emptyPayloadHash)
	}
}

func TestURIEncodePath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "/"},
		{"/", "/"},
		{"/bucket/oll/1.png", "/bucket/oll/1.png"},
		{"/pll/Aa.png", "/pll/Aa.png"},
		{"/a b+c~d_e-f", "/a%20b%2Bc~d_e-f"},
		{"/é", "/%C3%A9"},
	}
	for _, tt := range tests {
		if got := uriEncodePath(tt.in); got != tt.want {
			t.Errorf("uriEncodePath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

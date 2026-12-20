package discord

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetGatewayBotSendsAuthenticatedRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v10/gateway/bot" {
			t.Errorf("request = %s %s, want GET /api/v10/gateway/bot", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bot secret" {
			t.Errorf("Authorization = %q, want %q", got, "Bot secret")
		}
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "DiscordBot (") {
			t.Errorf("User-Agent = %q, want DiscordBot (url, version)", got)
		}
	}))
	defer srv.Close()

	resp, err := testClient(t, srv, "secret").GetGatewayBot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestCreateInteractionResponse(t *testing.T) {
	srv, last := recordingServer(t, http.StatusNoContent)
	body := InteractionCallbackRequest{
		Type: CallbackChannelMessage,
		Data: &MessageRequest{Content: "hi", Flags: MessageFlagEphemeral},
	}

	resp, err := testClient(t, srv, "t").CreateInteractionResponse(t.Context(), 123, "tok-en", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := recordedRequest{
		method:      http.MethodPost,
		path:        "/api/v10/interactions/123/tok-en/callback",
		contentType: "application/json",
		body:        `{"type":4,"data":{"content":"hi","flags":64}}`,
	}
	if got := last(); got != want {
		t.Fatalf("request = %+v, want %+v", got, want)
	}
}

func TestBulkOverwriteCommands(t *testing.T) {
	cmds := []ApplicationCommandRequest{{Name: "help", Description: "View all available commands", Type: CommandChatInput}}
	const wantBody = `[{"name":"help","description":"View all available commands","type":1}]`
	tests := []struct {
		name     string
		call     func(*Client) (*http.Response, error)
		wantPath string
	}{
		{"global", func(c *Client) (*http.Response, error) {
			return c.BulkOverwriteGlobalCommands(t.Context(), 1, cmds)
		}, "/api/v10/applications/1/commands"},
		{"guild", func(c *Client) (*http.Response, error) {
			return c.BulkOverwriteGuildCommands(t.Context(), 1, 2, cmds)
		}, "/api/v10/applications/1/guilds/2/commands"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, last := recordingServer(t, http.StatusOK)
			resp, err := tt.call(testClient(t, srv, "t"))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			want := recordedRequest{method: http.MethodPut, path: tt.wantPath, contentType: "application/json", body: wantBody}
			if got := last(); got != want {
				t.Fatalf("request = %+v, want %+v", got, want)
			}
		})
	}
}

func TestCreateInteractionResponseResendsBodyAfter429(t *testing.T) {
	var (
		calls  atomic.Int32
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 0.01, "global": false}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	body := InteractionCallbackRequest{Type: CallbackChannelMessage, Data: &MessageRequest{Content: "hi"}}
	resp, err := testClient(t, srv, "t").CreateInteractionResponse(t.Context(), 1, "tok", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || calls.Load() != 2 {
		t.Fatalf("got %d after %d attempts, want 204 after 2", resp.StatusCode, calls.Load())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0] == "" || bodies[1] != bodies[0] {
		t.Fatalf("bodies = %q, want the same body sent twice", bodies)
	}
}

func TestNewClientDefaultsHTTPClient(t *testing.T) {
	if c := NewClient(nil, "t"); c.HTTPClient != http.DefaultClient {
		t.Fatal("NewClient(nil, …) did not fall back to http.DefaultClient")
	}
}

func TestDoRetriesAfter429(t *testing.T) {
	const wait = 100 * time.Millisecond
	tests := []struct {
		name  string
		write func(w http.ResponseWriter)
	}{
		{"retry_after in body", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprintf(w, `{"message": "You are being rate limited.", "retry_after": %v, "global": false}`, wait.Seconds())
		}},
		{"Retry-After header from Cloudflare", func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", fmt.Sprint(wait.Seconds()))
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("<html>error 1015</html>"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const payload = `{"content":"hi"}`
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if body, _ := io.ReadAll(r.Body); string(body) != payload {
					t.Errorf("attempt %d sent body %q, want %q", n, body, payload)
				}
				if n == 1 {
					tt.write(w)
				}
			}))
			defer srv.Close()
			c := testClient(t, srv, "t")

			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, apiURL+"/channels/1/messages", strings.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			resp, err := c.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || calls.Load() != 2 {
				t.Fatalf("got %d after %d attempts, want 200 after 2", resp.StatusCode, calls.Load())
			}
			if d := time.Since(start); d < wait*8/10 {
				t.Fatalf("retried after %v, want a wait of about %v", d, wait)
			}
		})
	}
}

func TestDoReturns429AfterMaxRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 0.01, "global": false}`))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	resp, err := c.GetGatewayBot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || calls.Load() != maxRetries+1 {
		t.Fatalf("got %d after %d attempts, want 429 after %d", resp.StatusCode, calls.Load(), maxRetries+1)
	}
	if body, _ := io.ReadAll(resp.Body); !strings.Contains(string(body), "retry_after") {
		t.Fatalf("429 body = %q, want it still readable", body)
	}
}

// A wait that would outlast the request's deadline isn't started: the 429
// comes back at once, after one attempt, with its body readable.
func TestDoReturns429WhenWaitOutlastsDeadline(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 60, "global": false}`))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := time.Now()
	resp, err := c.GetGatewayBot(ctx)
	if err != nil {
		t.Fatalf("GetGatewayBot = %v, want the 429", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || calls.Load() != 1 {
		t.Fatalf("got %d after %d attempts, want 429 after 1", resp.StatusCode, calls.Load())
	}
	if waited := time.Since(start); waited > 5*time.Second {
		t.Fatalf("returned after %v, want at once", waited)
	}
	if body, _ := io.ReadAll(resp.Body); !strings.Contains(string(body), "retry_after") {
		t.Fatalf("429 body = %q, want it still readable", body)
	}
}

// With no deadline, a wait still ends when the context is cancelled.
func TestDoStopsWaitingWhenContextEnds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 60, "global": true}`))
	}))
	defer srv.Close()
	c := testClient(t, srv, "t")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := c.GetGatewayBot(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetGatewayBot = %v, want the wait cut short by the cancel", err)
	}
}

// multipartPart is one part of a multipart body a test server received.
type multipartPart struct {
	name, filename, contentType, body string
}

// multipartServer answers every request with status, and records the last
// request's method, path and multipart parts.
func multipartServer(t *testing.T, status int) (*httptest.Server, func() (method, path string, parts []multipartPart)) {
	t.Helper()
	var (
		mu           sync.Mutex
		method, path string
		parts        []multipartPart
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mr, err := r.MultipartReader()
		if err != nil {
			t.Errorf("not a multipart body: %v (Content-Type %q)", err, r.Header.Get("Content-Type"))
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var got []multipartPart
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Errorf("read part: %v", err)
				break
			}
			body, _ := io.ReadAll(p)
			got = append(got, multipartPart{p.FormName(), p.FileName(), p.Header.Get("Content-Type"), string(body)})
		}
		mu.Lock()
		method, path, parts = r.Method, r.URL.Path, got
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, func() (string, string, []multipartPart) {
		mu.Lock()
		defer mu.Unlock()
		return method, path, parts
	}
}

func TestEditOriginalInteractionResponse(t *testing.T) {
	srv, last := recordingServer(t, http.StatusOK)
	resp, err := testClient(t, srv, "t").EditOriginalInteractionResponse(t.Context(), 200, "tok-en", MessageRequest{Content: "done"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := recordedRequest{
		method:      http.MethodPatch,
		path:        "/api/v10/webhooks/200/tok-en/messages/@original",
		contentType: "application/json",
		body:        `{"content":"done"}`,
	}
	if got := last(); got != want {
		t.Fatalf("request = %+v, want %+v", got, want)
	}
}

// A message with files goes as multipart: payload_json first, listing each
// file in attachments, then files[n] with the file's name and type.
func TestEditOriginalInteractionResponseWithFile(t *testing.T) {
	srv, last := multipartServer(t, http.StatusOK)
	msg := MessageRequest{
		Embeds: []EmbedRequest{{Title: "Your 3x3 Scramble", Image: &EmbedImageRequest{URL: "attachment://rubiks_cube.png"}}},
		Files:  []File{{Name: "rubiks_cube.png", Data: []byte("\x89PNG fake")}},
	}
	resp, err := testClient(t, srv, "t").EditOriginalInteractionResponse(t.Context(), 200, "tok", msg)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	method, path, parts := last()
	if method != http.MethodPatch || path != "/api/v10/webhooks/200/tok/messages/@original" {
		t.Errorf("request = %s %s, want PATCH of @original", method, path)
	}
	want := []multipartPart{
		{
			name:        "payload_json",
			contentType: "application/json",
			body:        `{"embeds":[{"title":"Your 3x3 Scramble","image":{"url":"attachment://rubiks_cube.png"}}],"attachments":[{"id":0,"filename":"rubiks_cube.png"}]}`,
		},
		{name: "files[0]", filename: "rubiks_cube.png", contentType: "image/png", body: "\x89PNG fake"},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %+v, want %+v", parts, want)
	}
	for i := range want {
		if parts[i] != want[i] {
			t.Errorf("part %d = %+v, want %+v", i, parts[i], want[i])
		}
	}
	if len(msg.Attachments) != 0 {
		t.Errorf("the caller's message was changed: Attachments = %+v", msg.Attachments)
	}
}

// A type-4 reply can carry a file too: payload_json holds the whole callback.
func TestCreateInteractionResponseWithFile(t *testing.T) {
	srv, last := multipartServer(t, http.StatusNoContent)
	data := &MessageRequest{Content: "here", Files: []File{{Name: "a.png", Data: []byte("png")}}}
	resp, err := testClient(t, srv, "t").CreateInteractionResponse(t.Context(), 1, "tok", InteractionCallbackRequest{Type: CallbackChannelMessage, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	_, path, parts := last()
	if path != "/api/v10/interactions/1/tok/callback" || len(parts) != 2 {
		t.Fatalf("got %s with parts %+v, want the callback with 2 parts", path, parts)
	}
	if want := `{"type":4,"data":{"content":"here","attachments":[{"id":0,"filename":"a.png"}]}}`; parts[0].body != want {
		t.Errorf("payload_json = %s, want %s", parts[0].body, want)
	}
	if parts[1].name != "files[0]" || parts[1].body != "png" {
		t.Errorf("file part = %+v, want files[0] holding the file", parts[1])
	}
	if len(data.Attachments) != 0 {
		t.Errorf("the caller's message was changed: Attachments = %+v", data.Attachments)
	}
}

// After a 429 the multipart body is sent again in full, file included.
func TestEditOriginalResendsFileAfter429(t *testing.T) {
	var (
		calls  atomic.Int32
		mu     sync.Mutex
		bodies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"retry_after": 0.01}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	msg := MessageRequest{Files: []File{{Name: "x.png", Data: []byte("picture bytes")}}}
	resp, err := testClient(t, srv, "t").EditOriginalInteractionResponse(t.Context(), 1, "tok", msg)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || !strings.Contains(bodies[0], "picture bytes") || bodies[1] != bodies[0] {
		t.Fatalf("bodies = %q, want the same multipart body, file included, sent twice", bodies)
	}
}

func TestCreateFollowupMessage(t *testing.T) {
	srv, last := recordingServer(t, http.StatusOK)
	msg := MessageRequest{Content: "Want a daily reminder?", Flags: MessageFlagEphemeral}
	resp, err := testClient(t, srv, "t").CreateFollowupMessage(t.Context(), 200, "tok-en", msg)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	want := recordedRequest{
		method:      http.MethodPost,
		path:        "/api/v10/webhooks/200/tok-en",
		contentType: "application/json",
		body:        `{"content":"Want a daily reminder?","flags":64}`,
	}
	if got := last(); got != want {
		t.Fatalf("request = %+v, want %+v", got, want)
	}
}

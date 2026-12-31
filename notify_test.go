package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// TestShoutrrrGenericJSON pins the webhook format that Home Assistant automations rely on
// (see docs/home-assistant.md): a generic+http channel with template=json posts a
// JSON object whose "title" is the notification title and whose "message" ends with the
// one-time start link. A shoutrrr update that changes this fails here, not in a home.
func TestShoutrrrGenericJSON(t *testing.T) {
	type request struct {
		method, path, contentType string
		body                      map[string]any
	}
	got := make(chan request, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		req := request{method: r.Method, path: r.URL.Path, contentType: r.Header.Get("Content-Type")}
		if err := json.Unmarshal(raw, &req.body); err != nil {
			t.Errorf("body is not a JSON object: %v\n%s", err, raw)
		}
		got <- req
	}))
	defer srv.Close()

	const token = "AbCdEfGhIjKlMnOpQrStUvWxYz012-_9"
	link := "http://192.168.1.10:8080/go/" + token
	m := message{
		Title:  "📱 Time to back up Anna's iPhone",
		Body:   "Last backup: 2 days ago.",
		Button: "Back up now",
		Link:   link,
	}
	channel := "generic+" + srv.URL + "/api/webhook/iowncloud-test?template=json"
	if err := (&App{}).sendShoutrrr(channel, m); err != nil {
		t.Fatal(err)
	}
	req := <-got

	if req.method != http.MethodPost || req.path != "/api/webhook/iowncloud-test" {
		t.Errorf("request %s %s, want POST /api/webhook/iowncloud-test", req.method, req.path)
	}
	if !strings.HasPrefix(req.contentType, "application/json") {
		t.Errorf("Content-Type %q, want application/json", req.contentType)
	}
	if title, _ := req.body["title"].(string); title != m.Title {
		t.Errorf("title %q, want %q", title, m.Title)
	}
	msg, _ := req.body["message"].(string)
	if !strings.HasPrefix(msg, m.Body) || !strings.HasSuffix(msg, "Back up now: "+link) {
		t.Errorf("message %q, want the body followed by %q", msg, "Back up now: "+link)
	}
	// The automation in docs/home-assistant.md extracts the token with this expression.
	if f := regexp.MustCompile(`/go/([A-Za-z0-9_-]{32})`).FindStringSubmatch(msg); f == nil || f[1] != token {
		t.Errorf("token not found in message %q", msg)
	}
}

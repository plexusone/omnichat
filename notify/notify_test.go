package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// recorder is an http.RoundTripper that records the request and answers
// with status, so tests need no listening socket.
type recorder struct {
	status int
	err    error
	req    *http.Request
	body   []byte
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.req = req
	b, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	r.body = b
	if r.err != nil {
		return nil, r.err
	}
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}}, nil
}

func newTest(t *testing.T, rawURL string, status int) (*Webhook, *recorder) {
	t.Helper()
	rec := &recorder{status: status}
	w, err := NewWebhook(rawURL, WithHTTPClient(&http.Client{Transport: rec}))
	if err != nil {
		t.Fatal(err)
	}
	return w, rec
}

const (
	slackURL   = "https://hooks.slack.com/services/T000/B000/XXXX"
	discordURL = "https://discord.com/api/webhooks/123/abc"
)

func TestServiceOf(t *testing.T) {
	cases := map[string]Service{
		slackURL:   ServiceSlack,
		discordURL: ServiceDiscord,
		"https://discordapp.com/api/webhooks/1/x":     ServiceDiscord,
		"https://canary.discord.com/api/webhooks/1/x": ServiceDiscord,
		"https://discord.com/channels/1":              ServiceGeneric,
		"https://example.com/hook":                    ServiceGeneric,
		"https://hooks.slack.com.example.com/x":       ServiceGeneric,
	}
	for raw, want := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := ServiceOf(u); got != want {
			t.Errorf("ServiceOf(%s) = %s, want %s", raw, got, want)
		}
	}
}

func TestNewWebhookRejects(t *testing.T) {
	for _, raw := range []string{"", "hooks.slack.com/x", "http://hooks.slack.com/x", "ftp://example.com/x"} {
		_, err := NewWebhook(raw)
		if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("NewWebhook(%q) error = %v, want ErrInvalidURL", raw, err)
		}
		if raw != "" && err != nil && strings.Contains(err.Error(), raw) {
			t.Errorf("error repeats the URL: %v", err)
		}
	}
	if _, err := NewWebhook("http://127.0.0.1:8080/hook"); err != nil {
		t.Errorf("loopback http refused: %v", err)
	}
	if _, err := NewWebhook(slackURL, WithService("teams")); !errors.Is(err, ErrInvalidURL) {
		t.Errorf("unknown service accepted: %v", err)
	}
}

func TestSlack(t *testing.T) {
	w, rec := newTest(t, slackURL, http.StatusOK)
	err := w.Notify(context.Background(), Notice{
		Title: "Mail halted", Text: "Sign-in mail stopped <!channel> & more",
		Fields: []Field{{Name: "Window", Value: "day"}}, Level: LevelCritical,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.req.Method != http.MethodPost || rec.req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request = %s %s", rec.req.Method, rec.req.Header.Get("Content-Type"))
	}
	var got map[string]any
	if err := json.Unmarshal(rec.body, &got); err != nil {
		t.Fatal(err)
	}
	text, ok := got["text"].(string)
	if !ok {
		t.Fatalf("no text: %s", rec.body)
	}
	want := "*[CRITICAL] Mail halted*\nSign-in mail stopped &lt;!channel&gt; &amp; more\n*Window:* day"
	if text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
}

func TestDiscord(t *testing.T) {
	w, rec := newTest(t, discordURL, http.StatusNoContent)
	if err := w.Notify(context.Background(), Notice{Title: "Mail_halted", Text: "@everyone " + strings.Repeat("x", 3000)}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Content         string `json:"content"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal(rec.body, &got); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Content, `**Mail\_halted**`) {
		t.Errorf("content starts %q", got.Content[:20])
	}
	if n := len([]rune(got.Content)); n != discordContentLimit {
		t.Errorf("content is %d characters, want %d", n, discordContentLimit)
	}
	if got.AllowedMentions.Parse == nil || len(got.AllowedMentions.Parse) != 0 {
		t.Errorf("allowed_mentions.parse = %v, want empty", got.AllowedMentions.Parse)
	}
}

func TestGeneric(t *testing.T) {
	w, rec := newTest(t, "https://example.com/hook", http.StatusAccepted)
	if err := w.Notify(context.Background(), Notice{Title: "t", Fields: []Field{{"a", "b"}}}); err != nil {
		t.Fatal(err)
	}
	want := `{"title":"t","level":"info","fields":[{"name":"a","value":"b"}]}`
	if string(rec.body) != want {
		t.Errorf("body = %s, want %s", rec.body, want)
	}
}

func TestErrorsHideTheURL(t *testing.T) {
	w, rec := newTest(t, slackURL, http.StatusForbidden)
	err := w.Notify(context.Background(), Notice{Title: "t"})
	var se *StatusError
	if !errors.As(err, &se) || se.StatusCode != http.StatusForbidden || se.Service != ServiceSlack {
		t.Fatalf("error = %v, want a 403 StatusError", err)
	}
	rec.err = errors.New("connection refused")
	err = w.Notify(context.Background(), Notice{Title: "t"})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "XXXX") || strings.Contains(err.Error(), "hooks.slack.com") {
		t.Errorf("error leaks the URL: %v", err)
	}
}

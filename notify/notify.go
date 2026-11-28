// Package notify posts short notices for people, such as operational
// alerts, to a chat service's incoming webhook. It needs no bot, token or
// connection: the webhook URL is the whole configuration, and it decides the
// service, so moving an alert from Slack to Discord changes only the URL.
//
// A webhook URL is a credential: anyone holding it can post to the channel.
// Keep it out of configuration files and logs. Errors from this package never
// include it.
package notify

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Level is how urgent a notice is. Services that can show it do; others
// prefix the text.
type Level string

const (
	// LevelInfo is for information that needs no action.
	LevelInfo Level = "info"
	// LevelWarning is for something that may need attention.
	LevelWarning Level = "warning"
	// LevelCritical is for something that needs attention now.
	LevelCritical Level = "critical"
)

// Notice is a short message for people.
type Notice struct {
	// Title is a one-line summary.
	Title string
	// Text is plain text; services' markup in it is escaped.
	Text string
	// Fields are name and value pairs shown after the text, in order.
	Fields []Field
	// Level is how urgent the notice is. Default: LevelInfo.
	Level Level
}

// Field is a name and value shown in a notice.
type Field struct {
	Name  string
	Value string
}

// Notifier delivers notices.
type Notifier interface {
	Notify(ctx context.Context, n Notice) error
}

// Service is the chat service a webhook belongs to.
type Service string

const (
	// ServiceSlack is a Slack incoming webhook (hooks.slack.com).
	ServiceSlack Service = "slack"
	// ServiceDiscord is a Discord channel webhook (discord.com/api/webhooks).
	ServiceDiscord Service = "discord"
	// ServiceGeneric is any other URL, which receives the notice as JSON.
	ServiceGeneric Service = "generic"
)

// DefaultTimeout bounds one delivery when no HTTP client is given.
const DefaultTimeout = 10 * time.Second

// ErrInvalidURL reports a webhook URL that cannot be used.
var ErrInvalidURL = errors.New("notify: invalid webhook URL")

// Option configures a webhook notifier.
type Option func(*Webhook)

// WithHTTPClient sets the HTTP client deliveries use. Default: a client with
// DefaultTimeout.
func WithHTTPClient(c *http.Client) Option {
	return func(w *Webhook) { w.client = c }
}

// WithService sets the service instead of deciding it from the URL's host,
// for a webhook behind a proxy.
func WithService(s Service) Option {
	return func(w *Webhook) { w.service = s }
}

// Webhook posts notices to one incoming webhook.
type Webhook struct {
	url     string
	service Service
	client  *http.Client
}

// NewWebhook returns a notifier for the incoming webhook at rawURL. The
// service follows from the host: hooks.slack.com is Slack, discord.com (and
// discordapp.com) under /api/webhooks/ is Discord, and anything else gets
// the generic JSON form. The URL must be https, or http to a loopback
// address for tests.
func NewWebhook(rawURL string, opts ...Option) (*Webhook, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		// The parse error repeats the URL, which is a credential.
		return nil, fmt.Errorf("%w: not an absolute URL", ErrInvalidURL)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopback(u.Hostname()) {
			return nil, fmt.Errorf("%w: http is allowed only to a loopback address", ErrInvalidURL)
		}
	default:
		return nil, fmt.Errorf("%w: scheme must be https", ErrInvalidURL)
	}
	w := &Webhook{url: u.String(), service: ServiceOf(u)}
	for _, opt := range opts {
		opt(w)
	}
	switch w.service {
	case ServiceSlack, ServiceDiscord, ServiceGeneric:
	default:
		return nil, fmt.Errorf("%w: unknown service %q", ErrInvalidURL, w.service)
	}
	if w.client == nil {
		w.client = &http.Client{Timeout: DefaultTimeout}
	}
	return w, nil
}

// ServiceOf is the service a webhook URL belongs to, by its host.
func ServiceOf(u *url.URL) Service {
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "hooks.slack.com":
		return ServiceSlack
	case (host == "discord.com" || host == "discordapp.com" ||
		strings.HasSuffix(host, ".discord.com")) && strings.HasPrefix(u.Path, "/api/webhooks/"):
		return ServiceDiscord
	default:
		return ServiceGeneric
	}
}

// Service is the service the notifier posts to.
func (w *Webhook) Service() Service { return w.service }

// Notify posts n. An error never includes the webhook URL.
func (w *Webhook) Notify(ctx context.Context, n Notice) error {
	if n.Level == "" {
		n.Level = LevelInfo
	}
	var body []byte
	var err error
	switch w.service {
	case ServiceSlack:
		body, err = slackPayload(n)
	case ServiceDiscord:
		body, err = discordPayload(n)
	default:
		body, err = genericPayload(n)
	}
	if err != nil {
		return fmt.Errorf("notify: encoding the %s notice: %w", w.service, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("notify: building the %s request", w.service)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return fmt.Errorf("notify: posting to the %s webhook: %w", w.service, withoutURL(err))
	}
	defer closeBody(resp)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &StatusError{Service: w.service, StatusCode: resp.StatusCode}
	}
	return nil
}

// StatusError is a webhook's refusal of a notice.
type StatusError struct {
	Service    Service
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("notify: the %s webhook answered %d %s", e.Service, e.StatusCode, http.StatusText(e.StatusCode))
}

// withoutURL drops the request URL that net/http puts in its errors.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}

// closeBody drains a little of the body, so the connection can be reused,
// and closes it.
func closeBody(resp *http.Response) {
	buf := make([]byte, 512)
	for i := 0; i < 8; i++ {
		if _, err := resp.Body.Read(buf); err != nil {
			break
		}
	}
	// The notice was delivered or refused already; a close error changes
	// neither.
	_ = resp.Body.Close()
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Package alert delivers keyword-match notifications. ntfy is the working
// channel in v0.1; SMTP is a stub that activates once credentials are
// configured.
package alert

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Alert is one notification about an upcoming meeting.
type Alert struct {
	MeetingTitle  string
	Board         string
	Start         time.Time
	DaysRemaining int
	Keywords      []string
	Snippet       string
	Link          string
}

func (a Alert) Title() string {
	when := a.Start.Format("Mon Jan 2, 3:04 PM")
	switch {
	case a.DaysRemaining < 0:
		return fmt.Sprintf("%s (%s, already held)", a.MeetingTitle, when)
	case a.DaysRemaining == 0:
		return fmt.Sprintf("%s TODAY %s", a.MeetingTitle, when)
	case a.DaysRemaining == 1:
		return fmt.Sprintf("%s TOMORROW %s", a.MeetingTitle, when)
	default:
		return fmt.Sprintf("%s in %d days (%s)", a.MeetingTitle, a.DaysRemaining, when)
	}
}

func (a Alert) Body() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Matched: %s\n", strings.Join(a.Keywords, ", "))
	if a.Snippet != "" {
		fmt.Fprintf(&b, "\n%s\n", a.Snippet)
	}
	if a.Link != "" {
		fmt.Fprintf(&b, "\nAgenda: %s", a.Link)
	}
	return b.String()
}

// Notifier delivers alerts over one channel.
type Notifier interface {
	Name() string
	Send(ctx context.Context, a Alert) error
}

// Ntfy publishes to an ntfy topic. Subscribe to the topic in the ntfy app to
// receive pushes. Topics are public knowledge-of-name, which is acceptable
// here because alert content is already-public agenda text.
type Ntfy struct {
	Server string // e.g. https://ntfy.sh
	Topic  string
	HTTP   *http.Client
}

func (n *Ntfy) Name() string { return "ntfy" }

func (n *Ntfy) Send(ctx context.Context, a Alert) error {
	url := strings.TrimSuffix(n.Server, "/") + "/" + n.Topic
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(a.Body()))
	if err != nil {
		return err
	}
	req.Header.Set("Title", a.Title())
	req.Header.Set("Tags", "classical_building")
	if a.DaysRemaining >= 0 && a.DaysRemaining <= 2 {
		req.Header.Set("Priority", "high")
	}
	if a.Link != "" {
		req.Header.Set("Click", a.Link)
	}
	client := n.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("ntfy publish: %s: %s", resp.Status, body)
	}
	return nil
}

// SMTP is a stub. It is wired into the config but refuses to send until a
// host and credentials are configured. TODO(v0.2): implement with net/smtp
// once Nick supplies a Gmail app password (env CIVICWATCH_SMTP_PASSWORD).
type SMTP struct {
	Host string
	Port int
	From string
	To   string
}

func (s *SMTP) Name() string { return "smtp" }

func (s *SMTP) Send(ctx context.Context, a Alert) error {
	return fmt.Errorf("smtp notifier not configured yet (stub); set smtp host, from, to in config and implement send")
}

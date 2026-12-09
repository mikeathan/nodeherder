package notify

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// NtfyChannel delivers to one ntfy server/topic pair (spec 105 ADR-001).
// The topic rides the request path, so errors from this channel must never
// wrap the underlying *url.Error (which embeds the topic): callers get
// ErrSendFailed plus a status code at most.
type NtfyChannel struct {
	ServerURL string
	Topic     string
	Client    *http.Client
}

// ntfyPriorityNames maps the 1..5 wire priority to ntfy header values.
var ntfyPriorityNames = map[int]string{
	1: "min",
	2: "low",
	3: "default",
	4: "high",
	5: "max",
}

// Send POSTs the message body to {server}/{topic} with Title/Priority
// headers. One attempt, bounded by the caller's context (defensively
// re-bounded here); the response body is drained (capped) and discarded.
func (c *NtfyChannel) Send(ctx context.Context, msg Message) error {
	server := strings.TrimSpace(c.ServerURL)
	if server == "" {
		server = "https://ntfy.sh"
	}
	topic := strings.TrimSpace(c.Topic)
	if topic == "" {
		return ErrNotConfigured
	}
	endpoint := strings.TrimSuffix(server, "/") + "/" + url.PathEscape(topic)

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, SendTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(msg.Body))
	if err != nil {
		// The endpoint contains the topic; report only the category.
		return fmt.Errorf("%w: build request", ErrSendFailed)
	}
	if msg.Title != "" {
		req.Header.Set("Title", msg.Title)
	}
	if name, ok := ntfyPriorityNames[msg.Priority]; ok && msg.Priority != 3 {
		req.Header.Set("Priority", name)
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")

	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: SendTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		// Deliberately not wrapped: *url.Error embeds the topic URL.
		return fmt.Errorf("%w: request failed", ErrSendFailed)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%w: provider status %d", ErrSendFailed, resp.StatusCode)
	}
	return nil
}

var _ Channel = (*NtfyChannel)(nil)

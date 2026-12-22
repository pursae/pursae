package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Outbound webhooks of Web Builder forms (Settings › Web Builder › Webhook URLs): every accepted
// submission is posted as JSON to each URL. They share the Contact Form job (gontactWebhookRun), so
// they are retried with backoff, reach public addresses only, are signed the same way
// (X-Pursae-Signature: sha256=<hex HMAC-SHA256(body, secret)>) and are covered by the personal data
// exporter and eraser. The visitor's IP address is not sent.

const (
	wbFormWebhookOption       = "web_builder_form_webhooks"       // one URL per line
	wbFormWebhookSecretOption = "web_builder_form_webhook_secret" // "" = unsigned
	wbFormWebhookMax          = 10
	wbFormWebhookEvent        = "form.submitted"
)

// wbFormWebhookURLs are the valid http(s) URLs of raw, one per line, without repeats.
func wbFormWebhookURLs(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range strings.Split(raw, "\n") {
		v = strings.TrimSpace(v)
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(v) > 2000 || seen[v] {
			continue
		}
		seen[v] = true
		if out = append(out, v); len(out) == wbFormWebhookMax {
			break
		}
	}
	return out
}

// wbFormWebhooks queues the deliveries of a submission. A failure is logged only: the message is
// already stored and mailed.
func (s *Server) wbFormWebhooks(ctx context.Context, p *store.Post, link string, schema webbuilder.FormSchema, clean map[string]string, submission, userID int64) {
	urls := wbFormWebhookURLs(s.settings.String(wbFormWebhookOption))
	if len(urls) == 0 {
		return
	}
	body, err := json.Marshal(map[string]any{
		"event": wbFormWebhookEvent, "page_id": p.ID, "page_url": link, "section_id": schema.SectionID,
		"form_title": wbFormTitleOf(p, schema), "submission_id": submission,
		"submitted_at": time.Now().UTC().Format(time.RFC3339), "posted_data": clean,
	})
	if err != nil {
		return
	}
	for _, u := range urls {
		job := gontactWebhookJobPayload{URL: u, Secret: s.settings.String(wbFormWebhookSecretOption), Body: string(body), Form: p.ID,
			Event: wbFormWebhookEvent, Agent: "Pursae-WebBuilder Webhook", EmailFields: wbFormEmailFields(schema), UserID: userID}
		if err := s.queueJob(context.WithoutCancel(ctx), gontactWebhookJob, job, time.Time{}); err != nil {
			slog.Error("web builder form: queue webhook", "post", p.ID, "section", schema.SectionID, "err", err)
		}
	}
}

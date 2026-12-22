package server

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // G501: Mailchimp defines its member id as an MD5 sum
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wpgo/internal/webbuilder"
)

// Mailing list and CRM providers of Web Builder forms. A form names one (content key formList); its
// key and list are set in Settings › Web Builder. An accepted submission queues one job (the Contact
// Form webhook job with Provider set, so retries and the personal data tools cover it) and the job
// calls the provider. Adding a service means adding an entry to wbFormLists.

// wbFormContact is what a provider gets of a submission.
type wbFormContact struct{ Email, Name, Phone, Company string }

func (c wbFormContact) first() string { f, _, _ := strings.Cut(c.Name, " "); return f }
func (c wbFormContact) last() string {
	_, l, _ := strings.Cut(c.Name, " ")
	return strings.TrimSpace(l)
}

type wbFormList struct {
	ID, Name string
	KeyHint  string
	ListName string // "" = the provider needs no list
	ListRE   *regexp.Regexp
	KeyRE    *regexp.Regexp
	request  func(key, list string, c wbFormContact) (method, url string, header map[string]string, body any)
}

func (l wbFormList) keyOption() string  { return "web_builder_form_" + l.ID + "_api_key" }
func (l wbFormList) listOption() string { return "web_builder_form_" + l.ID + "_list" }

var (
	wbListKeyRE       = regexp.MustCompile(`^[A-Za-z0-9._-]{10,1000}$`)
	wbListNumberRE    = regexp.MustCompile(`^[0-9]{1,20}$`)
	wbMailchimpKeyRE  = regexp.MustCompile(`^[A-Za-z0-9]{10,64}-[a-z]{2}[0-9]{1,3}$`)
	wbMailchimpListRE = regexp.MustCompile(`^[A-Za-z0-9]{4,40}$`)
)

// wbNonEmpty drops empty values, so a provider never overwrites a stored value with nothing.
func wbNonEmpty(kv map[string]string) map[string]string {
	for k, v := range kv {
		if v == "" {
			delete(kv, k)
		}
	}
	return kv
}

var wbFormLists = []wbFormList{
	{ID: "mailchimp", Name: "Mailchimp", KeyHint: "Account › Extras › API keys; ends with the data center, like -us21.", ListName: "Audience ID", ListRE: wbMailchimpListRE, KeyRE: wbMailchimpKeyRE,
		request: func(key, list string, c wbFormContact) (string, string, map[string]string, any) {
			dc := key[strings.LastIndexByte(key, '-')+1:]
			sum := md5.Sum([]byte(strings.ToLower(c.Email))) //nolint:gosec // G401: Mailchimp's member id, not a security use
			// status_if_new keeps the status of someone who unsubscribed; "pending" sends the confirmation email.
			body := map[string]any{"email_address": c.Email, "status_if_new": "pending"}
			if m := wbNonEmpty(map[string]string{"FNAME": c.first(), "LNAME": c.last()}); len(m) > 0 {
				body["merge_fields"] = m
			}
			return http.MethodPut, "https://" + dc + ".api.mailchimp.com/3.0/lists/" + list + "/members/" + hex.EncodeToString(sum[:]),
				map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte("pursae:"+key))}, body
		}},
	{ID: "brevo", Name: "Brevo", KeyHint: "Settings › SMTP & API › API keys.", ListName: "List number", ListRE: wbListNumberRE, KeyRE: wbListKeyRE,
		request: func(key, list string, c wbFormContact) (string, string, map[string]string, any) {
			n, _ := strconv.ParseInt(list, 10, 64)
			body := map[string]any{"email": c.Email, "listIds": []int64{n}, "updateEnabled": true}
			if m := wbNonEmpty(map[string]string{"FIRSTNAME": c.first(), "LASTNAME": c.last()}); len(m) > 0 {
				body["attributes"] = m
			}
			return http.MethodPost, "https://api.brevo.com/v3/contacts", map[string]string{"api-key": key}, body
		}},
	{ID: "mailerlite", Name: "MailerLite", KeyHint: "Integrations › API.", ListName: "Group ID", ListRE: wbListNumberRE, KeyRE: wbListKeyRE,
		request: func(key, list string, c wbFormContact) (string, string, map[string]string, any) {
			body := map[string]any{"email": c.Email, "groups": []string{list}}
			if m := wbNonEmpty(map[string]string{"name": c.first(), "last_name": c.last(), "phone": c.Phone, "company": c.Company}); len(m) > 0 {
				body["fields"] = m
			}
			return http.MethodPost, "https://connect.mailerlite.com/api/subscribers", map[string]string{"Authorization": "Bearer " + key}, body
		}},
	{ID: "hubspot", Name: "HubSpot", KeyHint: "The access token of a private app that may write contacts.", KeyRE: wbListKeyRE,
		request: func(key, _ string, c wbFormContact) (string, string, map[string]string, any) {
			props := wbNonEmpty(map[string]string{"email": c.Email, "firstname": c.first(), "lastname": c.last(), "phone": c.Phone, "company": c.Company})
			return http.MethodPost, "https://api.hubapi.com/crm/v3/objects/contacts/batch/upsert", map[string]string{"Authorization": "Bearer " + key},
				map[string]any{"inputs": []any{map[string]any{"idProperty": "email", "id": c.Email, "properties": props}}}
		}},
}

func wbFormListByID(id string) (wbFormList, bool) {
	for _, l := range wbFormLists {
		if l.ID == id {
			return l, true
		}
	}
	return wbFormList{}, false
}

// ready reports whether the provider's settings are complete.
func (l wbFormList) ready(key, list string) bool {
	return l.KeyRE.MatchString(key) && (l.ListRE == nil || l.ListRE.MatchString(list))
}

// wbFormListQueue adds the sender to the form's mailing list, later in the job queue. A form with
// sign-up boxes adds only people who ticked one.
func (s *Server) wbFormListQueue(ctx context.Context, postID int64, schema webbuilder.FormSchema, clean map[string]string, userID int64) {
	l, ok := wbFormListByID(schema.List)
	if !ok || !l.ready(s.settings.String(l.keyOption()), s.settings.String(l.listOption())) {
		return
	}
	email, asked, agreed := clean["email"], false, false
	for _, f := range schema.Fields {
		switch f.Type {
		case "email":
			email = defaultStr(email, clean[f.Name])
		case "optin":
			asked, agreed = true, agreed || clean[f.Name] == webbuilder.FormTicked
		}
	}
	if email == "" || (asked && !agreed) {
		return
	}
	body, _ := json.Marshal(map[string]any{"posted_data": wbNonEmpty(map[string]string{
		"email": email, "name": clean["name"], "phone": clean["phone"], "company": clean["company"]})})
	job := gontactWebhookJobPayload{Provider: l.ID, Body: string(body), Form: postID, EmailFields: []string{"email"}, UserID: userID}
	if err := s.queueJob(context.WithoutCancel(ctx), gontactWebhookJob, job, time.Time{}); err != nil {
		slog.Error("web builder form: queue mailing list", "post", postID, "provider", l.ID, "err", err)
	}
}

// wbFormListRun calls the provider of a queued job; an error makes the queue retry it. An answer that
// a retry cannot change (a refused key or address) is logged and dropped.
func (s *Server) wbFormListRun(ctx context.Context, job gontactWebhookJobPayload) error {
	l, ok := wbFormListByID(job.Provider)
	key, list := "", ""
	if ok {
		key, list = s.settings.String(l.keyOption()), s.settings.String(l.listOption())
	}
	var in struct {
		Posted map[string]string `json:"posted_data"`
	}
	if !ok || !l.ready(key, list) || json.Unmarshal([]byte(job.Body), &in) != nil || in.Posted["email"] == "" {
		return nil
	}
	method, to, header, body := l.request(key, list, wbFormContact{Email: in.Posted["email"], Name: in.Posted["name"], Phone: in.Posted["phone"], Company: in.Posted["company"]})
	raw, err := json.Marshal(body)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, to, bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Pursae-WebBuilder")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := wbFormListClient.Do(req)
	if err != nil {
		var ue *url.Error // its text names the URL, which holds a hash of the address
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%s: %w", l.Name, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return fmt.Errorf("%s answered HTTP %d", l.Name, resp.StatusCode)
	}
	slog.Warn("web builder form: the mailing list refused a contact", "provider", l.ID, "status", resp.StatusCode, "post", job.Form)
	return nil
}

// wbFormListClient is replaced in tests.
var wbFormListClient interface {
	Do(*http.Request) (*http.Response, error)
} = gooWebhookClient

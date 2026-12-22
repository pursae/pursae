package mail

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTruncatePreservesUTF8(t *testing.T) {
	for _, s := range []string{
		"x" + strings.Repeat("€", 200),
		"xy" + strings.Repeat("😀", 100),
		strings.Repeat("é", 200) + "tail",
	} {
		if got := truncate(s, 300); !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
			t.Errorf("truncate produced %q", got)
		}
	}
}

func TestMessageIDPreservesLargeJSONNumber(t *testing.T) {
	a := &API{Mailer: "sendlayer"}
	got, err := a.messageID(nil, []byte(`{"MessageID":9007199254740993}`))
	if err != nil || got != "9007199254740993" {
		t.Fatalf("message ID=%q err=%v", got, err)
	}
}

type auditRoundTripper func(*http.Request) (*http.Response, error)

func (f auditRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type auditFailingBody struct{ err error }

func (b auditFailingBody) Read([]byte) (int, error) { return 0, b.err }
func (b auditFailingBody) Close() error             { return nil }

func TestAPIReportsResponseReadError(t *testing.T) {
	want := errors.New("response interrupted")
	a := &API{Mailer: "mandrill", Opts: map[string]string{"api_key": "key"}, Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: auditFailingBody{want}}, nil
	})}}
	_, err := a.Send(context.Background(), Email{FromEmail: "f@example.test", To: []string{"t@example.test"}, Text: "hello"})
	if !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
}

func TestOAuthReportsResponseReadError(t *testing.T) {
	want := errors.New("response interrupted")
	o := &OAuth{Mailer: "gmail", Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: auditFailingBody{want}}, nil
	})}}
	if _, err := o.Exchange(context.Background(), "code"); !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
}

func TestOAuthAccountRejectsIncompleteResponse(t *testing.T) {
	for _, tc := range []struct{ provider, body string }{
		{"gmail", `{`}, {"gmail", `{}`}, {"outlook", `{}`},
		{"zoho", `{"data":[{"accountId":"42"}]}`}, {"zoho", `{"data":[{"mailboxAddress":"z@example.test"}]}`},
	} {
		o := &OAuth{Mailer: tc.provider, Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}}
		if _, _, err := o.Account(context.Background(), "token"); err == nil {
			t.Errorf("%s accepted %s", tc.provider, tc.body)
		}
	}
}

func TestOAuthAccountKeepsLargeNumericID(t *testing.T) {
	o := &OAuth{Mailer: "zoho", Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":[{"accountId":123456789012345678,"mailboxAddress":"z@example.test"}]}`))}, nil
	})}}
	_, id, err := o.Account(context.Background(), "token")
	if err != nil || id != "123456789012345678" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestAPIRejectsMixedInvalidToRecipients(t *testing.T) {
	calls := 0
	a := &API{Mailer: "resend", Opts: map[string]string{"api_key": "key"}, Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":"ok"}`))}, nil
	})}}
	_, err := a.Send(context.Background(), Email{FromEmail: "f@example.test", To: []string{"good@example.test", "invalid address"}, Text: "hello"})
	if err == nil || calls != 0 {
		t.Fatalf("error=%v requests=%d", err, calls)
	}
}

func TestBuildNormalizesMixedLineEndings(t *testing.T) {
	m := &Mailer{From: "sender@example.test"}
	raw, err := m.Build(Message{To: []string{"a@example.test"}, Body: "one\r\ntwo\nthree"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if err != nil || string(body) != "one\r\ntwo\r\nthree" {
		t.Fatalf("decoded body=%q err=%v", body, err)
	}
}

func TestBuildAndFileDelivery(t *testing.T) {
	dir := t.TempDir()
	m := &Mailer{From: "My Site <wordpress@example.test>", Dir: dir}
	raw, err := m.Build(Message{To: []string{"a@example.test"}, Subject: "Héllo [My Site]", Body: "Line one\nLine two"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{"From: My Site <wordpress@example.test>", "To: a@example.test", "Subject: =?utf-8?q?", "Content-Type: text/plain; charset=UTF-8", "Line one\r\nLine two"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if _, err := m.Build(Message{To: []string{"not an address"}}); err == nil {
		t.Error("invalid recipient accepted")
	}
	if err := m.Send(context.Background(), Message{To: []string{"a@example.test"}, Subject: "x", Body: "y", HTML: "<p>y</p>"}); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.eml"))
	if len(files) != 1 {
		t.Fatalf("want 1 .eml, got %d", len(files))
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), "multipart/alternative") {
		t.Error("html part missing")
	}
}

func TestBuildPreservesUnicodeAttachmentFilename(t *testing.T) {
	m := &Mailer{From: "a@example.test"}
	raw, err := m.Build(Message{To: []string{"b@example.test"}, Attachments: []Attachment{{Name: "résumé.pdf", Data: []byte("x")}}})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(msg.Body, params["boundary"])
	if _, err := r.NextPart(); err != nil {
		t.Fatal(err)
	}
	part, err := r.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	_, params, err = mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	if err != nil || params["filename"] != "résumé.pdf" {
		t.Fatalf("params=%v err=%v", params, err)
	}
}

func TestBuildKeepsASCIIAttachmentParametersQuoted(t *testing.T) {
	raw, err := (&Mailer{From: "a@example.test"}).Build(Message{To: []string{"b@example.test"}, Attachments: []Attachment{{Name: "my-cv.txt", Data: []byte("x")}}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`filename="my-cv.txt"`)) || !bytes.Contains(raw, []byte(`name="my-cv.txt"`)) {
		t.Fatalf("missing quoted filename parameters:\n%s", raw)
	}
}

func TestBuildEncodesUnicodeDisplayNames(t *testing.T) {
	m := &Mailer{From: "Gönderen <sender@example.test>"}
	raw, err := m.Build(Message{To: []string{"Özlem <to@example.test>"}, Cc: []string{"José <cc@example.test>"}})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for key, name := range map[string]string{"From": "Gönderen", "To": "Özlem", "Cc": "José"} {
		value := msg.Header.Get(key)
		for _, r := range value {
			if r > 127 {
				t.Errorf("%s contains unencoded character: %q", key, value)
			}
		}
		a, err := mail.ParseAddress(value)
		if err != nil || a.Name != name {
			t.Errorf("%s = %q: %v", key, value, err)
		}
	}
}

func TestBuildReplyToAndAttachmentNameAreHeaderSafe(t *testing.T) {
	m := &Mailer{From: "Site <wordpress@example.test>"}
	raw, err := m.Build(Message{To: []string{"a@example.test"}, Subject: "s", Body: "b",
		ReplyTo:     "x@example.test\r\nBcc: victim@example.test\r\nContent-Type: text/html",
		Attachments: []Attachment{{Name: `a".exe"; x="y.pdf`, Data: []byte("d")}}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if strings.Contains(s, "Bcc:") || strings.Contains(s, "Reply-To") || strings.Contains(s, "victim@") {
		t.Fatalf("Reply-To injected headers:\n%s", s)
	}
	if strings.Contains(s, `filename="a"`) {
		t.Fatalf("attachment name broke out of its quotes:\n%s", s)
	}
	raw, _ = m.Build(Message{To: []string{"a@example.test"}, Subject: "s", Body: "b", ReplyTo: "Jo Doe <jo@example.test>"})
	if !strings.Contains(string(raw), "Reply-To: \"Jo Doe\" <jo@example.test>\r\n") {
		t.Fatalf("valid Reply-To lost:\n%s", raw)
	}
}

func TestAPIUsesRecipientAcceptance(t *testing.T) {
	for _, tc := range []struct {
		mailer, response, id string
		failed               bool
	}{
		{"mandrill", `[{"status":"rejected","reject_reason":"policy"},{"status":"sent","_id":"accepted"}]`, "accepted", false},
		{"mandrill", `[{"status":"rejected","reject_reason":"policy"},{"status":"invalid"}]`, "", true},
		{"sparkpost", `{"results":{"id":"rejected","total_accepted_recipients":0,"total_rejected_recipients":2}}`, "", true},
		{"sparkpost", `{"results":{"id":"partial","total_accepted_recipients":1,"total_rejected_recipients":1}}`, "partial", false},
	} {
		a := &API{Mailer: tc.mailer, Opts: map[string]string{"api_key": "key"}, Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
		})}}
		id, err := a.Send(context.Background(), Email{
			FromEmail: "from@example.test",
			To:        []string{"one@example.test", "two@example.test"},
			Text:      "example",
		})
		if id != tc.id || (err != nil) != tc.failed {
			t.Errorf("%s sent ID %q, error %v", tc.mailer, id, err)
		}
	}
}

func TestOAuthRejectsPartiallyDecodedToken(t *testing.T) {
	o := &OAuth{Mailer: "gmail", Client: &http.Client{Transport: auditRoundTripper(func(*http.Request) (*http.Response, error) {
		const response = `{"access_token":"token","expires_in":{"invalid":true}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}}
	if token, err := o.Exchange(context.Background(), "code"); err == nil || token != nil {
		t.Fatalf("exchange returned a token from an invalid response, err=%v", err)
	}
}

func TestAttachmentContentTypeSanitized(t *testing.T) {
	for in, want := range map[string]string{
		"":                                 "application/octet-stream",
		"text/plain; charset=utf-8":        "text/plain; charset=utf-8",
		"text/plain\r\nBcc: x@example.com": "application/octet-stream",
		"not a type":                       "application/octet-stream",
		"IMAGE/PNG":                        "image/png",
	} {
		if got := attachmentContentType(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	m := &Mailer{From: "a@example.com"}
	raw, err := m.Build(Message{To: []string{"b@example.com"}, Subject: "s", Body: "t",
		Attachments: []Attachment{{Name: "a.txt", ContentType: "text/plain\r\nBcc: evil@example.com", Data: []byte("x")}}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("evil@example.com")) {
		t.Fatalf("header injected:\n%s", raw)
	}
}

func TestFallbackEMLPrivateAndSwept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mail")
	m := &Mailer{From: "a@example.com", Dir: dir}
	send := func() {
		if err := m.Send(context.Background(), Message{To: []string{"b@example.com"}, Subject: "s", Body: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	// Windows has no Unix permission bits; the modes are only checked elsewhere.
	unixModes := runtime.GOOS != "windows"
	if st, err := os.Stat(dir); err != nil || (unixModes && st.Mode().Perm() != 0o700) {
		t.Fatalf("dir mode: %v %v", st.Mode(), err)
	}
	old := filepath.Join(dir, "old.eml")
	if err := os.WriteFile(old, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-emlMaxAge - time.Hour)
	_ = os.Chtimes(old, past, past)
	send()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old .eml not swept: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("want 2 messages, got %d", len(entries))
	}
	for _, e := range entries {
		info, _ := e.Info()
		if unixModes && info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", e.Name(), info.Mode())
		}
	}
}

// Two fallback messages written in the same clock tick (Windows' clock is coarse) keep both files.
func TestWriteEMLSameTick(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		if err := writeEML(dir, at, []byte(fmt.Sprintf("message %d", i))); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 {
		t.Fatalf("want 3 files, got %d", len(entries))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		seen[string(b)] = true
	}
	if len(seen) != 3 {
		t.Fatalf("a message was overwritten: %v", seen)
	}
}

// A relay that accepts the message and closes the connection without answering QUIT: the mail was
// delivered, so Send must not report a failure (the queue would send it again, up to five times).
func TestSendIgnoresQuitAfterAcceptedData(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan bool, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 test")
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					say("250 queued")
					accepted <- true
					return // closes without waiting for QUIT
				}
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 test")
			case cmd == "DATA":
				inData = true
				say("354 go")
			default:
				say("250 ok")
			}
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	m := &Mailer{Host: host, Port: port, From: "site@example.test"}
	err = m.Send(context.Background(), Message{To: []string{"a@example.test"}, Subject: "s", Body: "b"})
	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("the server never got the message")
	}
	if err != nil {
		t.Fatalf("Send after an accepted DATA: %v, want nil", err)
	}
}

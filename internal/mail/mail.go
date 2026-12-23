// Package mail sends e-mail for WordPress Go (wp_mail()): SMTP with STARTTLS when configured,
// otherwise .eml files in a directory so development sites never lose a message.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Message is one e-mail. Body is plain text; HTML is optional and sent as multipart/alternative.
// From overrides the mailer's From address; Cc and Bcc are extra recipients (Bcc never shows in the
// headers); Attachments are sent as multipart/mixed parts.
type Message struct {
	To          []string
	Subject     string
	Body        string
	HTML        string
	ReplyTo     string
	From        string       `json:",omitempty"`
	Cc          []string     `json:",omitempty"`
	Bcc         []string     `json:",omitempty"`
	Attachments []Attachment `json:",omitempty"`
	// Kind names the kind of notification ("password_reset", "goo_new_order", ...) so mail plugins
	// can classify a message without parsing its subject; empty for ordinary mail.
	Kind string `json:",omitempty"`
	// Unsubscribe is the https address that stops this kind of mail, for the List-Unsubscribe header mail
	// programs show as a button. The address must accept a POST without a page or login (RFC 8058).
	Unsubscribe string `json:",omitempty"`
}

// Attachment is a file attached to a message.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// Mailer delivers messages.
type Mailer struct {
	Host, Port, User, Pass string
	From                   string // "Site Name <wordpress@example.com>"
	Dir                    string // fallback directory for .eml files
	// Transport, when set, takes over delivery (the WPGO Mail SMTP plugin); Send hands it the
	// message unchanged so it can pick the From, the mailer and the connection itself.
	Transport Transport
}

// Configured reports whether real delivery (SMTP) is set up.
func (m *Mailer) Configured() bool { return m.Host != "" }

// Build renders a message as RFC 5322 bytes.
func (m *Mailer) Build(msg Message) ([]byte, error) {
	if len(msg.To) == 0 {
		return nil, fmt.Errorf("mail: no recipients")
	}
	for _, to := range append(append(append([]string{}, msg.To...), msg.Cc...), msg.Bcc...) {
		if _, err := mail.ParseAddress(to); err != nil {
			return nil, fmt.Errorf("mail: invalid recipient %q", to)
		}
	}
	var b bytes.Buffer
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	domain := "localhost"
	if a, err := mail.ParseAddress(m.From); err == nil {
		if i := strings.LastIndex(a.Address, "@"); i > 0 {
			domain = a.Address[i+1:]
		}
	}
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", addressHeader(m.from(msg)))
	addresses := func(in []string) string {
		out := make([]string, len(in))
		for i, a := range in {
			out[i] = addressHeader(a)
		}
		return strings.Join(out, ", ")
	}
	h("To", addresses(msg.To))
	if len(msg.Cc) > 0 {
		h("Cc", addresses(msg.Cc))
	}
	if rt := cleanReplyTo(msg.ReplyTo); rt != "" {
		h("Reply-To", rt)
	}
	if u := cleanUnsubscribe(msg.Unsubscribe); u != "" {
		h("List-Unsubscribe", "<"+u+">")
		h("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	}
	h("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("X-Mailer", "Pursae")
	qp := func(s string) string {
		var q bytes.Buffer
		w := quotedprintable.NewWriter(&q)
		s = strings.ReplaceAll(s, "\r\n", "\n")
		_, _ = w.Write([]byte(strings.ReplaceAll(s, "\n", "\r\n")))
		_ = w.Close()
		return q.String()
	}
	if len(msg.Attachments) > 0 {
		mixed := "wpgo-mixed-" + hex.EncodeToString(id)
		h("Content-Type", `multipart/mixed; boundary="`+mixed+`"`)
		b.WriteString("\r\n--" + mixed + "\r\n")
		body := msg
		body.Attachments = nil
		part, err := m.bodyPart(body, id, qp)
		if err != nil {
			return nil, err
		}
		b.Write(part)
		for _, a := range msg.Attachments {
			ct := attachmentContentType(a.ContentType)
			name := attachmentParameter("name", a.Name)
			disposition := "attachment" + attachmentParameter("filename", a.Name)
			b.WriteString("\r\n--" + mixed + "\r\nContent-Type: " + ct + name + "\r\nContent-Transfer-Encoding: base64\r\n" +
				"Content-Disposition: " + disposition + "\r\n\r\n")
			enc := base64.StdEncoding.EncodeToString(a.Data)
			for len(enc) > 76 {
				b.WriteString(enc[:76] + "\r\n")
				enc = enc[76:]
			}
			b.WriteString(enc + "\r\n")
		}
		b.WriteString("--" + mixed + "--\r\n")
		return b.Bytes(), nil
	}
	part, err := m.bodyPart(msg, id, qp)
	if err != nil {
		return nil, err
	}
	b.Write(part)
	return b.Bytes(), nil
}

// attachmentContentType returns a's media type as a header-safe value: a value that does not parse as
// a media type (or carries CR/LF, which would inject headers) becomes application/octet-stream.
func attachmentContentType(ct string) string {
	if ct == "" || strings.ContainsAny(ct, "\r\n") {
		return "application/octet-stream"
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return "application/octet-stream"
	}
	if out := mime.FormatMediaType(mt, params); out != "" {
		return out
	}
	return "application/octet-stream"
}

// Keep ASCII token parameters quoted as in earlier messages; extended MIME
// parameters carry non-ASCII filenames without encoded-word ambiguity.
func attachmentParameter(key, value string) string {
	param := strings.TrimPrefix(mime.FormatMediaType("x", map[string]string{key: value}), "x")
	prefix := "; " + key + "="
	if strings.HasPrefix(param, prefix) {
		v := strings.TrimPrefix(param, prefix)
		if !strings.HasPrefix(v, `"`) {
			return prefix + `"` + v + `"`
		}
	}
	return param
}

// Encode non-ASCII display names as MIME encoded words, while retaining the
// original formatting for ordinary ASCII addresses.
func addressHeader(value string) string {
	a, err := mail.ParseAddress(value)
	if err != nil {
		return value
	}
	for _, r := range a.Name {
		if r > 127 {
			return a.String()
		}
	}
	return value
}

// cleanReplyTo is a Reply-To value safe for a header: one valid address, re-encoded, or "" when the
// value is not an address (PHPMailer's addReplyTo() drops those too). Callers pass visitor input
// (a comment author's e-mail, a form field), which must never carry line breaks into the headers.
func cleanReplyTo(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	a, err := mail.ParseAddress(v)
	if err != nil {
		return ""
	}
	return a.String()
}

// cleanUnsubscribe is a List-Unsubscribe address safe for a header, or "".
func cleanUnsubscribe(v string) string {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || strings.ContainsAny(v, "<>\r\n\t ,") {
		return ""
	}
	return v
}

// from is the From header: the message's own From when set, else the mailer's.
func (m *Mailer) from(msg Message) string {
	if msg.From != "" {
		if _, err := mail.ParseAddress(msg.From); err == nil {
			return msg.From
		}
	}
	return m.From
}

// bodyPart renders the Content-Type headers and the text (and HTML) body of a message.
func (m *Mailer) bodyPart(msg Message, id []byte, qp func(string) string) ([]byte, error) {
	var b bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	if msg.HTML == "" {
		h("Content-Type", "text/plain; charset=UTF-8")
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n" + qp(msg.Body))
		return b.Bytes(), nil
	}
	boundary := "wpgo-" + hex.EncodeToString(id)
	h("Content-Type", `multipart/alternative; boundary="`+boundary+`"`)
	b.WriteString("\r\n--" + boundary + "\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" + qp(msg.Body))
	b.WriteString("\r\n--" + boundary + "\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" + qp(msg.HTML))
	b.WriteString("\r\n--" + boundary + "--\r\n")
	return b.Bytes(), nil
}

// emlMaxAge is how long a fallback .eml file is kept.
const emlMaxAge = 14 * 24 * time.Hour

// writeEML stores one fallback message under a name from its time. Two messages in the same clock
// tick (Windows' clock is coarse) must not overwrite each other: the file is created exclusively and a
// taken name gets a counter.
func writeEML(dir string, at time.Time, raw []byte) error {
	stamp := at.Format("20060102-150405.000000000")
	for n := 0; ; n++ {
		name := stamp + ".eml"
		if n > 0 {
			name = fmt.Sprintf("%s-%d.eml", stamp, n)
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) && n < 1000 {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := f.Write(raw); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
}

// sweepEML removes the .eml files in dir last written before cutoff.
func sweepEML(dir string, cutoff time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".eml") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Send delivers a message by SMTP, or writes it to Dir when SMTP is not configured.
func (m *Mailer) Send(ctx context.Context, msg Message) error {
	msg.ReplyTo = cleanReplyTo(msg.ReplyTo) // the API mailers put it into their own headers too
	if m.Transport != nil {
		return m.Transport.Deliver(ctx, m, msg)
	}
	raw, err := m.Build(msg)
	if err != nil {
		return err
	}
	if !m.Configured() {
		if m.Dir == "" {
			return nil
		}
		// Messages carry password-reset links and personal data: owner-only, and swept after emlMaxAge.
		if err := os.MkdirAll(m.Dir, 0o700); err != nil {
			return err
		}
		sweepEML(m.Dir, time.Now().Add(-emlMaxAge))
		return writeEML(m.Dir, time.Now(), raw)
	}
	from := m.from(msg)
	if a, err := mail.ParseAddress(from); err == nil {
		from = a.Address
	}
	var rcpt []string
	for _, to := range append(append(append([]string{}, msg.To...), msg.Cc...), msg.Bcc...) {
		a, _ := mail.ParseAddress(to)
		rcpt = append(rcpt, a.Address)
	}
	addr := net.JoinHostPort(m.Host, m.Port)
	d := net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if m.Port == "465" {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && m.Port != "465" {
		if err := c.StartTLS(&tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if m.User != "" {
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Pass, m.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, r := range rcpt {
		if err := c.Rcpt(r); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	// The server accepted the message with its reply to the end of DATA. A relay that then closes
	// the connection without answering QUIT (or a deadline that runs out here) changes nothing about
	// that: reporting it as a failure would have the queue send the same mail again.
	_ = c.Quit()
	return nil
}

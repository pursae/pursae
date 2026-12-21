package server

import (
	"context"
	"strings"
	"testing"

	gomail "wpgo/internal/mail"
	"wpgo/internal/mail/smtptest"
)

// Without WordPress Go's own SMTP (PURSAE_SMTP_HOST) the e-mail alert used to go to an .eml file,
// so a site sending only through Pursae SMTP never got it. It now goes through another of the
// plugin's connections than the one that failed.
func TestMailSMTPAlertEmailUsesAnotherConnection(t *testing.T) {
	ts, c, srv := testServerBuilderOff(t)
	installAndLogin(t, ts, c)
	ctx := context.Background()
	if srv.mailer().Configured() {
		t.Skip("the test environment sets PURSAE_SMTP_HOST")
	}
	smtp := &smtptest.Server{}
	if err := smtp.Start(); err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	msTestBase = "http://127.0.0.1:1" // allows the loopback SMTP server
	defer func() { msTestBase = "" }()

	o := &msOptions{}
	o.Mail.Mailer = "smtp"
	o.Mailers = map[string]map[string]string{"smtp": {"host": smtp.Host(), "port": smtp.Port(), "encryption": "none"}}
	o.Connections = []msConn{{ID: "c1", Name: "Broken", Mailer: "sendgrid", Opts: map[string]string{}}}
	alert := gomail.Message{To: []string{"admin@example.test"}, Subject: "Pursae SMTP Alert", Body: "x"}
	srv.msAlertEmail(ctx, o, msResult{Conn: &o.Connections[0]}, alert)
	msgs := smtp.Messages()
	if len(msgs) != 1 || !strings.Contains(string(msgs[0].Data), "Pursae SMTP Alert") {
		t.Fatalf("alert not sent through the primary connection: %d messages", len(msgs))
	}
	// The failed connection itself is not tried again.
	srv.msAlertEmail(ctx, o, msResult{Conn: o.primary()}, alert)
	if len(smtp.Messages()) != 1 {
		t.Error("the alert went through the connection that had just failed")
	}
}

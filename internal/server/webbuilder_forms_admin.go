package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Stored form submissions on Settings › Web Builder: the newest wbFormListPer messages, or what looked like
// spam (?submissions=spam), with a delete action (selected rows, or all of the list) and "Not spam".

// wbSubmissionRow is one row of the submissions table.
type wbSubmissionRow struct {
	ID      int64
	Date    string
	Form    string
	PageURL string
	Fields  []wbSubmissionField
	Mailed  bool
	IP      string
	Spam    string // why it looks like spam
}

type wbSubmissionField struct{ Name, Value string }

func (s *Server) wbLoadSubmissions(c *gin.Context, d *wbSettingsData) {
	wb := s.store.WebBuilder()
	n, spam, err := wb.CountSubmissions(c)
	if err != nil {
		return
	}
	d.SubmissionTotal, d.SubmissionSpam, d.SubmissionSpamView = n, spam, c.Query("submissions") == "spam"
	if d.SubmissionSpamView {
		n = spam
	}
	list, err := wb.Submissions(c, d.SubmissionSpamView, wbFormListPer, 0)
	if err != nil {
		return
	}
	d.SubmissionMore = n > len(list)
	docs := map[int64]map[string]string{} // post → section/field → label
	for _, x := range list {
		labels, ok := docs[x.PostID]
		if !ok {
			labels = s.wbFormLabels(c, x.PostID)
			docs[x.PostID] = labels
		}
		row := wbSubmissionRowOf(x)
		row.Date = s.localeDate(s.userLocale(c), x.CreatedAt.In(s.loc()), defaultStr(s.settings.String("date_format"), "F j, Y")+" "+defaultStr(s.settings.String("time_format"), "g:i a"))
		row.Spam = wbSpamReasons[x.Spam]
		for i, f := range row.Fields {
			if l := labels[x.SectionID+"/field_"+f.Name]; l != "" {
				row.Fields[i].Name = l
			}
		}
		d.Submissions = append(d.Submissions, row)
	}
}

// wbSpamReasons are the reasons of the Suspicious list.
var wbSpamReasons = map[string]string{
	wbSpamHoneypot: "A field people cannot see was filled in.",
	wbSpamFast:     "Sent within two seconds of opening the page.",
	wbSpamWords:    "Contains a word from Settings › Discussion › Disallowed Comment Keys.",
}

// wbNotSpam makes messages of submissions taken for spam and does what the form would have done: the mail,
// the webhooks and the mailing list. A form that is no longer on its page only changes lists.
func (s *Server) wbNotSpam(ctx context.Context, ids []int64) (int, error) {
	list, err := s.store.WebBuilder().SubmissionsByID(ctx, ids)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, x := range list {
		ok, err := s.store.WebBuilder().SetSubmissionNotSpam(ctx, x.ID)
		if err != nil {
			return done, err
		}
		if !ok {
			continue
		}
		done++
		p, err := s.store.GetPost(ctx, x.PostID)
		if err != nil {
			continue
		}
		d, err := s.store.WebBuilder().Doc(ctx, x.PostID)
		if err != nil {
			continue
		}
		var doc webbuilder.DocState
		if json.Unmarshal(d.Doc, &doc) != nil {
			continue
		}
		schema, found := webbuilder.FindForm(&doc, x.SectionID)
		if !found {
			continue
		}
		if err := s.wbFormMail(ctx, p, x.PageURL, schema, x.Fields, x.IP, ""); err != nil {
			slog.Error("web builder form: mail", "post", p.ID, "section", x.SectionID, "err", err)
		} else if err := s.store.WebBuilder().SetSubmissionMailed(ctx, x.ID, true); err != nil {
			return done, err
		}
		s.wbFormWebhooks(ctx, p, x.PageURL, schema, x.Fields, x.ID, x.UserID)
		s.wbFormListQueue(ctx, p.ID, schema, x.Fields, x.UserID)
	}
	return done, nil
}

// wbFormLabels are the labels of the custom forms' own fields on a page, as it is now.
func (s *Server) wbFormLabels(ctx context.Context, postID int64) map[string]string {
	out := map[string]string{}
	d, err := s.store.WebBuilder().Doc(ctx, postID)
	if err != nil || d == nil || !strings.Contains(string(d.Doc), webbuilder.FormKeyFields) {
		return out
	}
	var doc webbuilder.DocState
	if json.Unmarshal(d.Doc, &doc) != nil {
		return out
	}
	for _, f := range webbuilder.FormSchemas(&doc) {
		for _, x := range f.Fields {
			if f.Variant == webbuilder.FormVariantCustom && strings.HasPrefix(x.Name, "field_") {
				out[f.SectionID+"/"+x.Name] = wbFormLine(x.Label)
			}
		}
	}
	return out
}

func wbSubmissionRowOf(x store.WebBuilderSubmission) wbSubmissionRow {
	row := wbSubmissionRow{ID: x.ID, Form: x.FormTitle, PageURL: x.PageURL, Mailed: x.Mailed, IP: x.IP}
	add := func(label, key string) {
		if v := x.Fields[key]; v != "" {
			row.Fields = append(row.Fields, wbSubmissionField{Name: label, Value: v})
		}
	}
	// The named fields, then a code form's own (field_<name>, by name), the message last. The
	// template (html/template) escapes every name and value.
	for _, name := range []string{"name", "email", "phone", "company", "subject", "date", "choice"} {
		add(name, name)
	}
	var extra []string
	for k := range x.Fields {
		if strings.HasPrefix(k, "field_") {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		add(strings.TrimPrefix(k, "field_"), k)
	}
	add("message", "message")
	return row
}

// wbSubmissionsAction deletes the selected submissions (wb_submissions=delete) or the whole list
// (=delete-all; submissions=spam names the list), or makes messages of the selected ones (=not-spam).
func (s *Server) wbSubmissionsAction(c *gin.Context) {
	var err error
	spam, msg := c.PostForm("submissions") == "spam", "submissions-deleted"
	var ids []int64
	for _, v := range c.PostFormArray("submission[]") {
		if id, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64); e == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	switch c.PostForm("wb_submissions") {
	case "delete":
		_, err = s.store.WebBuilder().DeleteSubmissions(c, ids)
	case "delete-all":
		_, err = s.store.WebBuilder().DeleteAllSubmissions(c, spam)
	case "not-spam":
		_, err = s.wbNotSpam(c, ids)
		msg = "submissions-not-spam"
	default:
		c.String(http.StatusBadRequest, "Unknown action.")
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, internalError(c, err))
		return
	}
	dest := wbSettingsURL + "&" + msg + "=1"
	if spam {
		dest += "&submissions=spam"
	}
	c.Redirect(http.StatusFound, dest+"#web-builder-submissions")
}

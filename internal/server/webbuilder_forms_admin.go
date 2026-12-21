package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"wpgo/internal/store"
	"wpgo/internal/webbuilder"
)

// Stored form submissions on Settings › Web Builder: the newest wbFormListPer rows with a delete
// action (selected rows, or all of them).

// wbSubmissionRow is one row of the submissions table.
type wbSubmissionRow struct {
	ID      int64
	Date    string
	Form    string
	PageURL string
	Fields  []wbSubmissionField
	Mailed  bool
	IP      string
}

type wbSubmissionField struct{ Name, Value string }

func (s *Server) wbLoadSubmissions(c *gin.Context, d *wbSettingsData) {
	wb := s.store.WebBuilder()
	n, err := wb.CountSubmissions(c)
	if err != nil {
		return
	}
	d.SubmissionTotal = n
	list, err := wb.Submissions(c, wbFormListPer, 0)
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
		for i, f := range row.Fields {
			if l := labels[x.SectionID+"/field_"+f.Name]; l != "" {
				row.Fields[i].Name = l
			}
		}
		d.Submissions = append(d.Submissions, row)
	}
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
	row := wbSubmissionRow{ID: x.ID, Date: x.CreatedAt.Format(time.DateTime), Form: x.FormTitle, PageURL: x.PageURL, Mailed: x.Mailed, IP: x.IP}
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

// wbSubmissionsAction deletes the selected submissions (wb_submissions=delete) or all (=delete-all).
func (s *Server) wbSubmissionsAction(c *gin.Context) {
	var err error
	switch c.PostForm("wb_submissions") {
	case "delete":
		var ids []int64
		for _, v := range c.PostFormArray("submission[]") {
			if id, e := strconv.ParseInt(strings.TrimSpace(v), 10, 64); e == nil && id > 0 {
				ids = append(ids, id)
			}
		}
		_, err = s.store.WebBuilder().DeleteSubmissions(c, ids)
	case "delete-all":
		_, err = s.store.WebBuilder().DeleteAllSubmissions(c)
	default:
		c.String(http.StatusBadRequest, "Unknown action.")
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, internalError(c, err))
		return
	}
	c.Redirect(http.StatusFound, wbSettingsURL+"&submissions-deleted=1")
}

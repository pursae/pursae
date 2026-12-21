package server

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
)

// Screens whose forms send one field per row (the menu editor, ~12 per item; the custom field
// boxes of the block editor, one per repeater cell) pass the multipart reader's 1000-part limit
// (GODEBUG multipartmaxparts) long before any size limit: ParseMultipartForm then fails and the
// handler sees an empty form. parseManyFieldsForm reads such a form itself, with a larger part
// limit and a byte limit for the values together.

const (
	manyFieldsMaxParts = 50000
	manyFieldsMaxBytes = 32 << 20
)

var errFormTooLarge = errors.New("form has too many fields or is too large")

// parseManyFieldsForm fills r.PostForm (and r.Form with the query) from a multipart body without the
// standard part limit; file parts are skipped. Other bodies go through ParseForm. A form parsed
// already is left as it is.
func parseManyFieldsForm(r *http.Request) error {
	if r.PostForm != nil {
		return nil
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		return r.ParseForm()
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return err
	}
	vals := url.Values{}
	budget := int64(manyFieldsMaxBytes)
	parts := 0
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		parts++
		if parts > manyFieldsMaxParts {
			return errFormTooLarge
		}
		name := p.FormName()
		if name == "" || p.FileName() != "" {
			_, _ = io.Copy(io.Discard, io.LimitReader(p, budget))
			continue
		}
		b, err := io.ReadAll(io.LimitReader(p, budget+1))
		if err != nil {
			return err
		}
		budget -= int64(len(b))
		if budget < 0 {
			return errFormTooLarge
		}
		vals.Add(name, string(b))
	}
	r.PostForm = vals
	form := url.Values{}
	for k, v := range r.URL.Query() {
		form[k] = append(form[k], v...)
	}
	for k, v := range vals {
		form[k] = append(form[k], v...)
	}
	r.Form = form
	r.MultipartForm = &multipart.Form{Value: vals, File: map[string][]*multipart.FileHeader{}}
	return nil
}
